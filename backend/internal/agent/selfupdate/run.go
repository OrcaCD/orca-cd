package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/version"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog"
)

const (
	preflightTimeout = 15 * time.Second
	pullTimeout      = 10 * time.Minute
	deliveryLimit    = 30 * time.Minute // retries of the final status
	updaterLimit     = 15 * time.Minute // wait for the updater to end

	defaultRetryInterval = 5 * time.Second

	maxCredentialsBytes = 1 << 20
)

type Gate interface {
	TryLock() bool
	Lock()
	Unlock()
}

type Sender interface {
	SendMessage(msg *messages.ClientMessage) error
}

type Config struct {
	API          API
	Gate         Gate
	Sender       Sender
	Connected    func() bool
	RegistryAuth func(ref string) (string, error)
	ReadFile     func(string) ([]byte, error)
	Disabled     bool
	Version      string
	Log          zerolog.Logger

	PollInterval  time.Duration
	RetryInterval time.Duration
}

type Manager struct {
	cfg      Config
	reporter *Reporter
}

func NewManager(cfg Config) *Manager {
	if cfg.PollInterval == 0 {
		cfg.PollInterval = defaultPollInterval
	}
	if cfg.RetryInterval == 0 {
		cfg.RetryInterval = defaultRetryInterval
	}
	reporter := NewReporter(ReporterConfig{API: cfg.API, ReadFile: cfg.ReadFile, Disabled: cfg.Disabled, Log: cfg.Log})
	return &Manager{cfg: cfg, reporter: reporter}
}

func (m *Manager) Installation(ctx context.Context) *messages.AgentInstallation {
	return m.reporter.Installation(ctx)
}

func (m *Manager) Handle(ctx context.Context, req *messages.AgentUpdateRequest) {
	log := m.cfg.Log.With().Str("request_id", req.RequestId).Str("target_version", req.TargetVersion).Logger()
	log.Info().Msg("agent update requested")

	if !m.cfg.Gate.TryLock() {
		m.deliver(ctx, failureStatus(req.RequestId, errors.New("the agent is busy with a deployment or an image check, try again in a moment")))
		return
	}
	held := true
	defer func() {
		if held {
			m.cfg.Gate.Unlock()
		}
	}()

	updaterID, err := m.start(ctx, req)
	if err != nil {
		log.Error().Err(err).Msg("agent update failed")
		m.deliver(ctx, failureStatus(req.RequestId, err))
		return
	}
	m.progress(req.RequestId, messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_REPLACING)

	// finish releases the gate.
	held = false
	m.finish(ctx, updaterID, req.RequestId)
}

func (m *Manager) start(ctx context.Context, req *messages.AgentUpdateRequest) (string, error) {
	api := m.cfg.API

	preflightCtx, cancel := context.WithTimeout(ctx, preflightTimeout)
	installation, err := Preflight(preflightCtx, api, m.cfg.ReadFile, m.cfg.Disabled)
	cancel()
	if err != nil {
		return "", err
	}
	if msg := blockerMessage(installation.Blocker); msg != "" {
		return "", errors.New(msg)
	}

	newRef, tag, err := m.targetRef(installation.ImageRef, req.TargetVersion)
	if err != nil {
		return "", err
	}

	if _, _, running, err := m.findUpdater(ctx); err != nil {
		return "", fmt.Errorf("look for a running update: %w", err)
	} else if running {
		return "", errors.New("an update is already in progress")
	}

	self, err := api.ContainerInspect(ctx, installation.ContainerID, client.ContainerInspectOptions{})
	if err != nil {
		return "", fmt.Errorf("inspect the agent container: %w", err)
	}

	// Pulling the configured ref moves the tag before the image is verified.
	tagMoved, launched := newRef == installation.ImageRef, false
	defer func() {
		if !tagMoved || launched {
			return
		}
		retagCtx := context.WithoutCancel(ctx)
		if _, tagErr := api.ImageTag(retagCtx, client.ImageTagOptions{Source: self.Container.Image, Target: installation.ImageRef}); tagErr != nil {
			m.cfg.Log.Warn().Err(tagErr).Str("image", installation.ImageRef).Msg("could not point the image tag to the running image again")
		}
	}()

	m.progress(req.RequestId, messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_PULLING)
	newImageID, err := m.pull(ctx, newRef, tag)
	if err != nil {
		return "", err
	}

	if _, err = api.ImageTag(ctx, client.ImageTagOptions{Source: newRef, Target: installation.ImageRef}); err != nil {
		return "", fmt.Errorf("tag the new image as %s: %w", installation.ImageRef, err)
	}
	tagMoved = true
	updaterID, err := m.launch(ctx, self.Container, Params{
		RequestID:  req.RequestId,
		Compose:    installation.Compose,
		ImageRef:   installation.ImageRef,
		OldImageID: self.Container.Image,
		NewImageID: newImageID,
	})
	if err != nil {
		return "", err
	}
	launched = true
	return updaterID, nil
}

func (m *Manager) targetRef(imageRef, target string) (ref, tag string, err error) {
	if !version.IsNewerRelease(m.cfg.Version, target) {
		return "", "", fmt.Errorf("version %q is not newer than the running version %q", target, m.cfg.Version)
	}
	tag, _ = version.ReleaseImageTag(target)

	repository, configuredTag, digest := splitImageRef(imageRef)
	if digest != "" {
		return "", "", fmt.Errorf("the image %s is pinned to a digest, update the agent manually", imageRef)
	}
	if configuredTag == "" {
		configuredTag = "latest"
	}
	if !version.ImageTagTracksRelease(configuredTag, tag) {
		return "", "", fmt.Errorf("the image tag %s does not cover version %s, update the agent manually", configuredTag, tag)
	}
	// Main builds have no tag per version.
	if configuredTag == "main" {
		return imageRef, tag, nil
	}
	return repository + ":" + tag, tag, nil
}

// pull pulls newRef and returns its ID if the version label matches tag.
func (m *Manager) pull(ctx context.Context, newRef, tag string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, pullTimeout)
	defer cancel()

	// A public image pulls without credentials.
	auth, _ := m.cfg.RegistryAuth(newRef)
	response, err := m.cfg.API.ImagePull(ctx, newRef, client.ImagePullOptions{RegistryAuth: auth})
	if err != nil {
		return "", fmt.Errorf("pull %s: %w", newRef, err)
	}
	defer func() { _ = response.Close() }()
	if err = response.Wait(ctx); err != nil {
		return "", fmt.Errorf("pull %s: %w", newRef, err)
	}

	pulled, err := m.cfg.API.ImageInspect(ctx, newRef)
	if err != nil {
		return "", fmt.Errorf("inspect %s: %w", newRef, err)
	}
	var label string
	if pulled.Config != nil {
		label = pulled.Config.Labels[VersionLabel]
	}
	switch {
	case label == "":
		return "", fmt.Errorf("the image %s has no %s label, it can't be verified", newRef, VersionLabel)
	case strings.TrimPrefix(label, "v") != tag:
		return "", fmt.Errorf("the image %s is version %s, not %s", newRef, label, tag)
	}
	return pulled.ID, nil
}

func (m *Manager) launch(ctx context.Context, self container.InspectResponse, params Params) (string, error) {
	credentials, err := m.registryCredentials(self)
	if err != nil {
		return "", err
	}
	spec := BuildUpdaterSpec(self, params, credentials)
	created, err := m.cfg.API.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config:           spec.Config,
		HostConfig:       spec.HostConfig,
		NetworkingConfig: spec.NetworkingConfig,
		Name:             spec.Name,
	})
	if err != nil {
		return "", fmt.Errorf("create the updater container: %w", err)
	}
	remove := func() {
		_, _ = m.cfg.API.ContainerRemove(context.WithoutCancel(ctx), created.ID, client.ContainerRemoveOptions{Force: true})
	}

	// Compose takes the use_api_socket credentials from its own client, the updater.
	if len(spec.Credentials) > 0 {
		archive, err := credentialsArchive(spec.Credentials)
		if err == nil {
			_, err = m.cfg.API.CopyToContainer(ctx, created.ID, client.CopyToContainerOptions{DestinationPath: "/", Content: archive})
		}
		if err != nil {
			remove()
			return "", fmt.Errorf("copy the registry credentials to the updater container: %w", err)
		}
	}
	if _, err = m.cfg.API.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		remove()
		return "", fmt.Errorf("start the updater container: %w", err)
	}
	return created.ID, nil
}

func (m *Manager) registryCredentials(self container.InspectResponse) ([]byte, error) {
	var dir string
	for _, variable := range self.Config.Env {
		if value, ok := strings.CutPrefix(variable, "DOCKER_CONFIG="); ok {
			dir = value
		}
	}
	if dir == "" {
		return nil, nil
	}

	content, err := m.cfg.ReadFile(path.Join(dir, "config.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("read the registry credentials of the agent: %w", err)
	case len(content) > maxCredentialsBytes:
		return nil, errors.New("the registry credentials of the agent are too large to pass on")
	}
	return content, nil
}

func splitImageRef(ref string) (repository, tag, digest string) {
	ref, digest, _ = strings.Cut(ref, "@")
	// A colon before the last slash is a port.
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		return ref[:i], ref[i+1:], digest
	}
	return ref, "", digest
}

func blockerMessage(blocker messages.AgentUpdateBlocker) string {
	switch blocker {
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_IN_CONTAINER:
		return "the agent does not run in a Docker container"
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_LOCAL_IMAGE:
		return "the agent image was built locally, there is nothing to pull"
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_ORCHESTRATED:
		return "the agent is managed by an orchestrator (Swarm or Kubernetes)"
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_COMPOSE:
		return "the agent container was not started with Docker Compose"
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_AUTO_REMOVE:
		return "the agent container was started with --rm"
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_DISABLED:
		return "self-update is disabled on this host (DISABLE_SELF_UPDATE)"
	}
	return ""
}

func (m *Manager) progress(requestID string, phase messages.AgentUpdatePhase) {
	if !m.cfg.Connected() {
		return
	}
	if err := m.send(&messages.AgentUpdateStatus{RequestId: requestID, Phase: phase}); err != nil {
		m.cfg.Log.Debug().Err(err).Msg("could not send the update progress")
	}
}

func failureStatus(requestID string, err error) *messages.AgentUpdateStatus {
	return &messages.AgentUpdateStatus{
		RequestId:    requestID,
		Phase:        messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED,
		ErrorMessage: err.Error(),
	}
}

func (m *Manager) send(status *messages.AgentUpdateStatus) error {
	return m.cfg.Sender.SendMessage(&messages.ClientMessage{
		Payload: &messages.ClientMessage_AgentUpdateStatus{AgentUpdateStatus: status},
	})
}

func (m *Manager) deliver(ctx context.Context, status *messages.AgentUpdateStatus) {
	deadline := time.Now().Add(deliveryLimit)
	for {
		if m.cfg.Connected() {
			err := m.send(status)
			if err == nil {
				return
			}
			m.cfg.Log.Debug().Err(err).Msg("could not send the update status, retrying")
		}
		if time.Now().After(deadline) {
			m.cfg.Log.Error().Str("request_id", status.RequestId).Msg("gave up sending the update status")
			return
		}
		select {
		case <-time.After(m.cfg.RetryInterval):
		case <-ctx.Done():
			return
		}
	}
}
