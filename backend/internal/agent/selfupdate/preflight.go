package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/OrcaCD/orca-cd/internal/agent/docker"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	composeapi "github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/client"
)

type Installation struct {
	ImageRef    string
	Blocker     messages.AgentUpdateBlocker
	ContainerID string
	Compose     ComposeProject
}

func (i Installation) Message() *messages.AgentInstallation {
	return &messages.AgentInstallation{ImageRef: i.ImageRef, Blocker: i.Blocker}
}

var orchestratorLabels = []string{"com.docker.swarm.service.id", "com.docker.swarm.task", "io.kubernetes.pod.name"}

func Preflight(ctx context.Context, api API, readFile func(string) ([]byte, error), disabled bool) (Installation, error) {
	id, err := docker.DetectContainerID(readFile)
	if errors.Is(err, docker.ErrNotContainerized) {
		return Installation{Blocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_IN_CONTAINER}, nil
	}
	if err != nil {
		return Installation{}, fmt.Errorf("find the agent container: %w", err)
	}

	result, err := api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return Installation{}, fmt.Errorf("inspect the agent container: %w", err)
	}
	self := result.Container
	if self.Config == nil || self.HostConfig == nil {
		return Installation{}, errors.New("the agent container has no configuration")
	}
	image, err := api.ImageInspect(ctx, self.Image)
	if err != nil {
		return Installation{}, fmt.Errorf("inspect the agent image: %w", err)
	}

	compose, isCompose := composeProjectOf(self.Config.Labels)
	installation := Installation{
		ImageRef:    self.Config.Image,
		ContainerID: self.ID,
		Compose:     compose,
	}
	switch {
	case disabled:
		installation.Blocker = messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_DISABLED
	case isOrchestrated(self.Config.Labels):
		installation.Blocker = messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_ORCHESTRATED
	case !isCompose:
		installation.Blocker = messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_COMPOSE
	case self.HostConfig.AutoRemove:
		installation.Blocker = messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_AUTO_REMOVE
	case docker.IsLocalImage(image):
		installation.Blocker = messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_LOCAL_IMAGE
	}
	return installation, nil
}

func composeProjectOf(labels map[string]string) (ComposeProject, bool) {
	project := ComposeProject{
		Name:        labels[composeapi.ProjectLabel],
		Service:     labels[composeapi.ServiceLabel],
		WorkingDir:  labels[composeapi.WorkingDirLabel],
		ConfigFiles: splitList(labels[composeapi.ConfigFilesLabel]),
		EnvFiles:    splitList(labels[composeapi.EnvironmentFileLabel]),
	}
	if project.Name == "" || project.Service == "" || len(project.ConfigFiles) == 0 || labels[composeapi.OneoffLabel] == "True" {
		return project, false
	}
	for _, p := range append([]string{project.WorkingDir}, append(project.ConfigFiles, project.EnvFiles...)...) {
		if !path.IsAbs(p) || path.Clean(p) == "/" {
			return project, false
		}
	}
	return project, true
}

func splitList(value string) []string {
	var out []string
	for item := range strings.SplitSeq(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func isOrchestrated(labels map[string]string) bool {
	for _, label := range orchestratorLabels {
		if _, ok := labels[label]; ok {
			return true
		}
	}
	return false
}
