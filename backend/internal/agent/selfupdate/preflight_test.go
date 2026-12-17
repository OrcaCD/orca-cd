package selfupdate

import (
	"errors"
	"os"
	"reflect"
	"testing"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/docker/compose/v5/pkg/api"
)

// agentCgroup is what the agent container reads about its own cgroup.
func agentCgroup(name string) ([]byte, error) {
	if name == "/proc/self/cgroup" {
		return []byte("0::/docker/" + testOldID + "\n"), nil
	}
	return nil, os.ErrNotExist
}

func notInContainer(string) ([]byte, error) { return nil, os.ErrNotExist }

func TestPreflight(t *testing.T) {
	tests := []struct {
		name        string
		mutate      func(s *scenario)
		readFile    func(string) ([]byte, error)
		disabled    bool
		wantBlocker messages.AgentUpdateBlocker
		wantRef     string
	}{
		{
			name:        "updatable",
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_UNSPECIFIED,
			wantRef:     testRef,
		},
		{
			name:        "not in a container",
			readFile:    notInContainer,
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_IN_CONTAINER,
		},
		{
			name:        "disabled",
			disabled:    true,
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_DISABLED,
			wantRef:     testRef,
		},
		{
			name: "locally built image",
			mutate: func(s *scenario) {
				image := s.docker.images[testOldImage]
				image.RepoDigests = nil
				s.docker.images[testOldImage] = image
			},
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_LOCAL_IMAGE,
			wantRef:     testRef,
		},
		{
			name: "swarm service",
			mutate: func(s *scenario) {
				s.docker.oldAgent().inspect.Config.Labels["com.docker.swarm.service.id"] = "abc"
			},
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_ORCHESTRATED,
			wantRef:     testRef,
		},
		{
			name: "kubernetes pod",
			mutate: func(s *scenario) {
				s.docker.oldAgent().inspect.Config.Labels["io.kubernetes.pod.name"] = "agent"
			},
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_ORCHESTRATED,
			wantRef:     testRef,
		},
		{
			name: "auto remove",
			mutate: func(s *scenario) {
				s.docker.oldAgent().inspect.HostConfig.AutoRemove = true
			},
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_AUTO_REMOVE,
			wantRef:     testRef,
		},
		{
			name: "started with docker run",
			mutate: func(s *scenario) {
				labels := s.docker.oldAgent().inspect.Config.Labels
				for _, label := range []string{api.ProjectLabel, api.ServiceLabel, api.WorkingDirLabel, api.ConfigFilesLabel, api.OneoffLabel} {
					delete(labels, label)
				}
			},
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_COMPOSE,
			wantRef:     testRef,
		},
		{
			name: "one-off container of docker compose run",
			mutate: func(s *scenario) {
				s.docker.oldAgent().inspect.Config.Labels[api.OneoffLabel] = "True"
			},
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_COMPOSE,
			wantRef:     testRef,
		},
		{
			name: "project files at a path that is not absolute",
			mutate: func(s *scenario) {
				s.docker.oldAgent().inspect.Config.Labels[api.ConfigFilesLabel] = "compose.yaml"
			},
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_COMPOSE,
			wantRef:     testRef,
		},
		{
			name: "project at the root of the host",
			mutate: func(s *scenario) {
				s.docker.oldAgent().inspect.Config.Labels[api.WorkingDirLabel] = "/"
			},
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_COMPOSE,
			wantRef:     testRef,
		},
		{
			name: "swarm service wins over a missing project",
			mutate: func(s *scenario) {
				labels := s.docker.oldAgent().inspect.Config.Labels
				delete(labels, api.ProjectLabel)
				labels["com.docker.swarm.task"] = "x"
			},
			wantBlocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_ORCHESTRATED,
			wantRef:     testRef,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newScenario(t)
			image := s.docker.images[testOldImage]
			image.RepoDigests = []string{"ghcr.io/orcacd/agent@sha256:abc"}
			s.docker.images[testOldImage] = image
			if tt.mutate != nil {
				tt.mutate(s)
			}
			readFile := tt.readFile
			if readFile == nil {
				readFile = agentCgroup
			}

			got, err := Preflight(t.Context(), s.docker, readFile, tt.disabled)

			if err != nil {
				t.Fatalf("Preflight: %v", err)
			}
			if got.Blocker != tt.wantBlocker {
				t.Errorf("blocker = %v, want %v", got.Blocker, tt.wantBlocker)
			}
			if got.ImageRef != tt.wantRef {
				t.Errorf("image ref = %q, want %q", got.ImageRef, tt.wantRef)
			}
			if tt.wantRef != "" && got.ContainerID != testOldID {
				t.Errorf("container = %q", got.ContainerID)
			}
		})
	}
}

func TestPreflight_ReadsTheComposeProject(t *testing.T) {
	s := newScenario(t)
	labels := s.docker.oldAgent().inspect.Config.Labels
	labels[api.WorkingDirLabel] = "/srv/orca"
	labels[api.ConfigFilesLabel] = "/srv/orca/compose.yaml, /srv/orca/compose.override.yaml"
	labels[api.EnvironmentFileLabel] = "/srv/orca/agent.env"

	got, err := Preflight(t.Context(), s.docker, agentCgroup, false)

	if err != nil {
		t.Fatalf("Preflight: %v", err)
	}
	want := ComposeProject{
		Name:        "orca",
		Service:     "agent",
		WorkingDir:  "/srv/orca",
		ConfigFiles: []string{"/srv/orca/compose.yaml", "/srv/orca/compose.override.yaml"},
		EnvFiles:    []string{"/srv/orca/agent.env"},
	}
	if !reflect.DeepEqual(got.Compose, want) {
		t.Errorf("compose = %+v, want %+v", got.Compose, want)
	}
}

func TestPreflight_DockerErrorsAreNotBlockers(t *testing.T) {
	s := newScenario(t)
	s.docker.fail["ContainerInspect"] = errors.New("daemon unreachable")

	if _, err := Preflight(t.Context(), s.docker, agentCgroup, false); err == nil {
		t.Error("expected an error")
	}
}

func TestPreflight_ImageInspectErrorIsNotABlocker(t *testing.T) {
	s := newScenario(t)
	s.docker.fail["ImageInspect"] = errors.New("daemon unreachable")

	if _, err := Preflight(t.Context(), s.docker, agentCgroup, false); err == nil {
		t.Error("expected an error")
	}
}

func TestInstallationMessage(t *testing.T) {
	got := Installation{ImageRef: testRef, Blocker: messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_DISABLED}.Message()
	if got.ImageRef != testRef || got.Blocker != messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_DISABLED {
		t.Errorf("message = %+v", got)
	}
}
