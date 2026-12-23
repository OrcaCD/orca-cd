package selfupdate

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog"
)

const (
	testTarget    = "1.2.0"
	testTargetRef = "ghcr.io/orcacd/agent:1.2.0"
)

type recordingSender struct {
	mu        sync.Mutex
	statuses  []*messages.AgentUpdateStatus
	failFirst int
	attempts  int
}

func (s *recordingSender) SendMessage(msg *messages.ClientMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attempts++
	if s.attempts <= s.failFirst {
		return errors.New("connection closed")
	}
	s.statuses = append(s.statuses, msg.GetAgentUpdateStatus())
	return nil
}

func (s *recordingSender) phases() []messages.AgentUpdatePhase {
	s.mu.Lock()
	defer s.mu.Unlock()
	var phases []messages.AgentUpdatePhase
	for _, status := range s.statuses {
		phases = append(phases, status.Phase)
	}
	return phases
}

func (s *recordingSender) last() *messages.AgentUpdateStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.statuses) == 0 {
		return nil
	}
	return s.statuses[len(s.statuses)-1]
}

type managerScenario struct {
	*scenario
	manager   *Manager
	sender    *recordingSender
	gate      *sync.RWMutex
	connected *atomic.Bool
}

// newManagerScenario sets up a running agent in a container that can be updated to testTarget.
func newManagerScenario(t *testing.T) *managerScenario {
	t.Helper()
	s := newScenario(t)

	self := s.docker.get(testOldID)
	self.inspect = agentContainer()
	self.inspect.Image = testOldImage
	self.inspect.State = &container.State{}
	self.running = true

	oldImage := s.docker.images[testOldImage]
	oldImage.RepoDigests = []string{"ghcr.io/orcacd/agent@sha256:old"}
	s.docker.images[testOldImage] = oldImage
	// The tag points to the old image until the new one is tagged.
	s.docker.images[testRef] = oldImage
	s.docker.images[testTargetRef] = imageResult(testImgNew, map[string]string{VersionLabel: testTarget})
	s.docker.images[testImgNew] = s.docker.images[testTargetRef]

	// The updater ends right away, with the result its test wants.
	s.docker.onStart = func(_ *fakeDocker, c *fakeContainer) {
		if c.inspect.Config.Labels[UpdaterLabel] != "" {
			c.running = false
			c.logs = resultLine(Result{RequestID: testRequest, Outcome: OutcomeRolledBack, Error: "unhealthy", OldImageID: testOldImage})
		}
	}

	sender := &recordingSender{}
	var gate sync.RWMutex
	var connected atomic.Bool
	connected.Store(true)
	manager := NewManager(Config{
		API:           s.docker,
		Gate:          &gate,
		Sender:        sender,
		Connected:     connected.Load,
		RegistryAuth:  func(string) (string, error) { return "", nil },
		ReadFile:      agentCgroup,
		Version:       "1.0.0",
		Log:           zerolog.Nop(),
		PollInterval:  time.Millisecond,
		RetryInterval: time.Millisecond,
	})
	return &managerScenario{scenario: s, manager: manager, sender: sender, gate: &gate, connected: &connected}
}

func resultLine(res Result) string {
	line, _ := json.Marshal(res)
	return "starting\n" + string(line) + "\n"
}

func (m *managerScenario) handle(target string) {
	m.t.Helper()
	m.manager.Handle(m.t.Context(), &messages.AgentUpdateRequest{RequestId: testRequest, TargetVersion: target})
}

func (m *managerScenario) wantFailure(contains string) {
	m.t.Helper()
	last := m.sender.last()
	if last == nil || last.Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED {
		m.t.Fatalf("statuses = %v, want a failure", m.sender.phases())
	}
	if !strings.Contains(last.ErrorMessage, contains) {
		m.t.Errorf("error = %q, want it to contain %q", last.ErrorMessage, contains)
	}
	if last.RequestId != testRequest {
		m.t.Errorf("request id = %q", last.RequestId)
	}
	if got := m.docker.called("ContainerCreate"); len(got) != 0 {
		m.t.Errorf("created containers = %v", got)
	}
	m.wantGateFree()
}

func (m *managerScenario) wantGateFree() {
	m.t.Helper()
	if !m.gate.TryLock() {
		m.t.Fatal("the maintenance gate is still held")
	}
	m.gate.Unlock()
}

func TestHandle_UpdatesAMainBuild(t *testing.T) {
	const mainRef = "ghcr.io/orcacd/agent:main"
	tests := []struct {
		name   string
		pulled string
		want   string
	}{
		{"main is the hub build", "main-200", testImgNew},
		{"main moved past the hub", "main-300", testOldImage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newManagerScenario(t)
			m.manager.cfg.Version = "main-100"
			m.docker.get(testOldID).inspect.Config.Image = mainRef
			m.docker.images[mainRef] = m.docker.images[testOldImage]
			m.docker.pulled = map[string]client.ImageInspectResult{
				mainRef: imageResult(testImgNew, map[string]string{VersionLabel: tt.pulled}),
			}

			m.handle("main-200")

			if got := m.docker.images[mainRef].ID; got != tt.want {
				t.Errorf("%s points to %s, want %s (statuses = %v)", mainRef, got, tt.want, m.sender.phases())
			}
		})
	}
}

func TestHandle_ReportsTheResultOfTheUpdater(t *testing.T) {
	tests := []struct {
		name    string
		outcome Outcome
		want    messages.AgentUpdatePhase
	}{
		{"rolled back", OutcomeRolledBack, messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_ROLLED_BACK},
		{"failed", OutcomeFailed, messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED},
		{"succeeded", OutcomeSucceeded, messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_COMPLETED},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newManagerScenario(t)
			m.docker.onStart = func(_ *fakeDocker, c *fakeContainer) {
				if c.inspect.Config.Labels[UpdaterLabel] == "" {
					return
				}
				if m.gate.TryLock() {
					t.Error("the gate is free while the updater runs")
					m.gate.Unlock()
				}
				c.running = false
				c.logs = resultLine(Result{RequestID: testRequest, Outcome: tt.outcome, Error: "because", Log: "tail", OldImageID: testOldImage})
			}

			m.handle(testTarget)

			want := []messages.AgentUpdatePhase{
				messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_PULLING,
				messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_REPLACING,
				tt.want,
			}
			if got := m.sender.phases(); !slices.Equal(got, want) {
				t.Fatalf("phases = %v, want %v", got, want)
			}
			last := m.sender.last()
			if last.ErrorMessage != "because" || last.LogTail != "tail" {
				t.Errorf("status = %+v", last)
			}
			m.wantGateFree()
			if names := m.docker.names(); slices.Contains(names, UpdaterContainerName) {
				t.Errorf("the updater was not removed: %v", names)
			}
			removesOldImage := slices.Contains(m.docker.removedImgs, testOldImage)
			if removesOldImage != (tt.outcome == OutcomeSucceeded) {
				t.Errorf("removed images = %v", m.docker.removedImgs)
			}
		})
	}
}

func TestHandle_PullsTheTargetAndTagsItAsConfigured(t *testing.T) {
	m := newManagerScenario(t)

	m.handle(testTarget)

	if got := m.docker.called("ImagePull"); !slices.Equal(got, []string{testTargetRef}) {
		t.Errorf("pulled = %v", got)
	}
	if got := m.docker.called("ImageTag"); !slices.Equal(got, []string{testTargetRef + "->" + testRef}) {
		t.Errorf("tagged = %v", got)
	}
	updater := m.docker.get(UpdaterContainerName)
	if updater != nil {
		t.Error("the updater is left behind")
	}
	if got := m.docker.called("ContainerCreate"); !slices.Equal(got, []string{UpdaterContainerName}) {
		t.Errorf("created = %v", got)
	}
}

func TestHandle_TellsTheUpdaterWhatToReplace(t *testing.T) {
	m := newManagerScenario(t)
	var args []string
	m.docker.onStart = func(_ *fakeDocker, c *fakeContainer) {
		if c.inspect.Config.Labels[UpdaterLabel] != "" {
			args = c.inspect.Config.Cmd
			c.running = false
			c.logs = resultLine(Result{RequestID: testRequest, Outcome: OutcomeSucceeded})
		}
	}

	m.handle(testTarget)

	if len(args) != 3 || args[1] != "--params" {
		t.Fatalf("args = %v", args)
	}
	var params Params
	if err := json.Unmarshal([]byte(args[2]), &params); err != nil {
		t.Fatal(err)
	}
	if params.Compose.Name != "orca" || params.Compose.Service != "agent" || !slices.Contains(params.Compose.ConfigFiles, "/srv/orca/compose.yaml") ||
		params.OldImageID != testOldImage || params.NewImageID != testImgNew || params.ImageRef != testRef || params.RequestID != testRequest {
		t.Errorf("params = %+v", params)
	}
}

// withCredentials gives the agent the Docker config Compose injects for use_api_socket.
func (m *managerScenario) withCredentials(read func(string) ([]byte, error)) {
	self := m.docker.get(testOldID)
	self.inspect.Config.Env = append(self.inspect.Config.Env, "DOCKER_CONFIG=/run/secrets/docker")
	m.manager.cfg.ReadFile = func(name string) ([]byte, error) {
		if strings.HasPrefix(name, "/run/secrets/docker/") {
			return read(name)
		}
		return agentCgroup(name)
	}
}

func TestHandle_PassesTheRegistryCredentialsToTheUpdater(t *testing.T) {
	m := newManagerScenario(t)
	m.withCredentials(func(name string) ([]byte, error) {
		if name != "/run/secrets/docker/config.json" {
			t.Errorf("read %s", name)
		}
		return []byte(`{"auths":{"ghcr.io":{}}}`), nil
	})
	var env []string
	var content []byte
	var mode int64
	m.docker.onStart = func(_ *fakeDocker, c *fakeContainer) {
		if c.inspect.Config.Labels[UpdaterLabel] == "" {
			return
		}
		env, content, mode = c.inspect.Config.Env, c.files["/run/secrets/docker/config.json"], c.fileModes["/run/secrets/docker/config.json"]
		c.running = false
		c.logs = resultLine(Result{RequestID: testRequest, Outcome: OutcomeSucceeded})
	}

	m.handle(testTarget)

	if m.sender.last() == nil || m.sender.last().Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_COMPLETED {
		t.Fatalf("phases = %v", m.sender.phases())
	}
	if !slices.Contains(env, "DOCKER_CONFIG=/run/secrets/docker") || string(content) != `{"auths":{"ghcr.io":{}}}` || mode != 0o600 {
		t.Errorf("env = %v, config = %q, mode = %o", env, content, mode)
	}
}

func TestHandle_WithoutRegistryCredentialsCopiesNothing(t *testing.T) {
	m := newManagerScenario(t)

	m.handle(testTarget)

	if got := m.docker.called("CopyToContainer"); len(got) != 0 {
		t.Errorf("copied to %v", got)
	}
}

func TestHandle_RegistryCredentialsThatCannotBePassedOnStopTheUpdate(t *testing.T) {
	tests := []struct {
		name   string
		read   func(string) ([]byte, error)
		mutate func(m *managerScenario)
		want   string
	}{
		{
			name: "unreadable",
			read: func(string) ([]byte, error) { return nil, errors.New("permission denied") },
			want: "permission denied",
		},
		{
			name: "too large",
			read: func(string) ([]byte, error) { return make([]byte, maxCredentialsBytes+1), nil },
			want: "too large",
		},
		{
			name:   "copy fails",
			read:   func(string) ([]byte, error) { return []byte("{}"), nil },
			mutate: func(m *managerScenario) { m.docker.fail["CopyToContainer"] = errors.New("no space left") },
			want:   "no space left",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newManagerScenario(t)
			m.withCredentials(tt.read)
			if tt.mutate != nil {
				tt.mutate(m)
			}

			m.handle(testTarget)

			last := m.sender.last()
			if last == nil || last.Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED || !strings.Contains(last.ErrorMessage, tt.want) {
				t.Fatalf("status = %+v", last)
			}
			if slices.Contains(m.docker.names(), UpdaterContainerName) {
				t.Error("the updater was left behind")
			}
			if got := m.docker.called("ContainerStart"); len(got) != 0 {
				t.Errorf("started = %v", got)
			}
			if got := m.docker.images[testRef].ID; got != testOldImage {
				t.Errorf("%s points to %s, want the image the agent runs", testRef, got)
			}
			m.wantGateFree()
		})
	}
}

func TestHandle_RefusesWhileBusy(t *testing.T) {
	m := newManagerScenario(t)
	m.gate.RLock()
	defer m.gate.RUnlock()

	m.manager.Handle(t.Context(), &messages.AgentUpdateRequest{RequestId: testRequest, TargetVersion: testTarget})

	last := m.sender.last()
	if last == nil || last.Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED || !strings.Contains(last.ErrorMessage, "busy") {
		t.Fatalf("status = %+v", last)
	}
	if got := m.docker.called("ImagePull"); len(got) != 0 {
		t.Errorf("pulled = %v", got)
	}
}

func TestHandle_Refusals(t *testing.T) {
	tests := []struct {
		name     string
		target   string
		mutate   func(m *managerScenario)
		disabled bool
		want     string
	}{
		{name: "same version", target: "1.0.0", want: "not newer"},
		{name: "older version", target: "0.9.0", want: "not newer"},
		{name: "not a release", target: "main", want: "not newer"},
		{name: "empty version", target: "", want: "not newer"},
		{
			name:   "pinned tag",
			target: testTarget,
			mutate: func(m *managerScenario) { m.docker.get(testOldID).inspect.Config.Image = "ghcr.io/orcacd/agent:1.0.0" },
			want:   "does not cover",
		},
		{
			name:   "digest",
			target: testTarget,
			mutate: func(m *managerScenario) {
				m.docker.get(testOldID).inspect.Config.Image = "ghcr.io/orcacd/agent:latest@sha256:abc"
			},
			want: "pinned",
		},
		{
			name:   "major tag that excludes the target",
			target: "2.0.0",
			mutate: func(m *managerScenario) { m.docker.get(testOldID).inspect.Config.Image = "ghcr.io/orcacd/agent:1" },
			want:   "does not cover",
		},
		{
			name:   "other tag",
			target: testTarget,
			mutate: func(m *managerScenario) { m.docker.get(testOldID).inspect.Config.Image = "ghcr.io/orcacd/agent:main" },
			want:   "does not cover",
		},
		{
			name:   "swarm",
			target: testTarget,
			mutate: func(m *managerScenario) {
				m.docker.get(testOldID).inspect.Config.Labels["com.docker.swarm.task"] = "x"
			},
			want: "orchestrator",
		},
		{
			name:   "not started with compose",
			target: testTarget,
			mutate: func(m *managerScenario) {
				delete(m.docker.get(testOldID).inspect.Config.Labels, "com.docker.compose.project")
			},
			want: "Docker Compose",
		},
		{name: "disabled", target: testTarget, disabled: true, want: "disabled"},
		{
			name:   "auto remove",
			target: testTarget,
			mutate: func(m *managerScenario) { m.docker.get(testOldID).inspect.HostConfig.AutoRemove = true },
			want:   "--rm",
		},
		{
			name:   "local image",
			target: testTarget,
			mutate: func(m *managerScenario) {
				image := m.docker.images[testOldImage]
				image.RepoDigests = nil
				m.docker.images[testOldImage] = image
			},
			want: "built locally",
		},
		{
			name:   "an updater exists",
			target: testTarget,
			mutate: func(m *managerScenario) {
				m.docker.addContainer(container.InspectResponse{
					ID:     "upd",
					Name:   "/" + UpdaterContainerName,
					Config: &container.Config{Labels: map[string]string{UpdaterLabel: "other"}},
				}, false)
			},
			want: "already",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newManagerScenario(t)
			if tt.mutate != nil {
				tt.mutate(m)
			}
			m.manager.cfg.Disabled = tt.disabled

			m.handle(tt.target)

			m.wantFailure(tt.want)
			if got := m.docker.called("ImagePull"); len(got) != 0 {
				t.Errorf("pulled = %v", got)
			}
		})
	}
}

func TestHandle_PullFailure(t *testing.T) {
	m := newManagerScenario(t)
	m.docker.pullErr = errors.New("manifest unknown")

	m.handle(testTarget)

	m.wantFailure("manifest unknown")
	if got := m.docker.called("ImageTag"); len(got) != 0 {
		t.Errorf("tagged = %v", got)
	}
}

func TestHandle_VersionLabelMustMatch(t *testing.T) {
	tests := []struct {
		name   string
		labels map[string]string
		want   string
	}{
		{"other version", map[string]string{VersionLabel: "1.3.0"}, "1.3.0"},
		{"no label", nil, "label"},
		{"prefixed label", map[string]string{VersionLabel: "v1.2.0"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newManagerScenario(t)
			pulled := m.docker.images[testTargetRef]
			pulled.Config = imageResult("", tt.labels).Config
			m.docker.images[testTargetRef] = pulled

			m.handle(testTarget)

			if tt.want == "" {
				if got := m.docker.called("ImageTag"); len(got) != 1 {
					t.Errorf("tagged = %v, want the label with a prefix accepted", got)
				}
				return
			}
			m.wantFailure(tt.want)
			if got := m.docker.called("ImageTag"); len(got) != 0 {
				t.Errorf("tagged = %v, a wrong image must not get the configured tag", got)
			}
		})
	}
}

func TestHandle_UpdaterCannotBeCreated(t *testing.T) {
	m := newManagerScenario(t)
	m.docker.fail["ContainerCreate"] = errors.New("name in use")

	m.handle(testTarget)

	last := m.sender.last()
	if last == nil || last.Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED || !strings.Contains(last.ErrorMessage, "name in use") {
		t.Fatalf("status = %+v", last)
	}
	m.wantGateFree()
	if got := m.docker.images[testRef].ID; got != testOldImage {
		t.Errorf("%s points to %s, want the image the agent runs", testRef, got)
	}
}

func TestHandle_UpdaterCrashed(t *testing.T) {
	m := newManagerScenario(t)
	m.docker.onStart = func(_ *fakeDocker, c *fakeContainer) {
		if c.inspect.Config.Labels[UpdaterLabel] != "" {
			c.running = false
			c.exitCode = 2
			c.logs = "panic: oops"
		}
	}

	m.handle(testTarget)

	last := m.sender.last()
	if last == nil || last.Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED {
		t.Fatalf("status = %+v", last)
	}
	if !strings.Contains(last.ErrorMessage, "exit code 2") || !strings.Contains(last.LogTail, "panic: oops") {
		t.Errorf("status = %+v", last)
	}
	m.wantGateFree()
}

func TestHandle_WaitsWhileTheUpdaterRestarts(t *testing.T) {
	m := newManagerScenario(t)
	m.docker.onStart = func(_ *fakeDocker, c *fakeContainer) {
		if c.inspect.Config.Labels[UpdaterLabel] == "" {
			return
		}
		// Crashed once and is restarting: no result yet.
		c.running = false
		c.exitCode = 1
		c.inspect.State.Restarting = true
		go func() {
			for len(m.docker.called("ContainerInspect")) < 10 {
				time.Sleep(time.Millisecond)
			}
			m.docker.mu.Lock()
			c.inspect.State.Restarting = false
			c.exitCode = 0
			c.logs = resultLine(Result{RequestID: testRequest, Outcome: OutcomeRolledBack})
			m.docker.mu.Unlock()
		}()
	}

	m.handle(testTarget)

	if last := m.sender.last(); last == nil || last.Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_ROLLED_BACK {
		t.Fatalf("status = %+v", last)
	}
}

func TestStatusIsRetriedUntilTheHubIsReachable(t *testing.T) {
	m := newManagerScenario(t)
	m.sender.failFirst = 3
	m.docker.onStart = func(_ *fakeDocker, c *fakeContainer) {
		if c.inspect.Config.Labels[UpdaterLabel] != "" {
			c.running = false
			c.logs = resultLine(Result{RequestID: testRequest, Outcome: OutcomeSucceeded})
		}
	}

	m.handle(testTarget)

	last := m.sender.last()
	if last == nil || last.Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_COMPLETED {
		t.Fatalf("phases = %v, want the result delivered after the retries", m.sender.phases())
	}
	if names := m.docker.names(); slices.Contains(names, UpdaterContainerName) {
		t.Error("the updater must be removed once the result is delivered")
	}
}

func TestResume_ReportsTheResultOfAnEarlierUpdater(t *testing.T) {
	m := newManagerScenario(t)
	updater := m.docker.addContainer(container.InspectResponse{
		ID:     "upd",
		Name:   "/" + UpdaterContainerName,
		Config: &container.Config{Labels: map[string]string{UpdaterLabel: testRequest}},
	}, true)
	updater.logs = ""

	m.manager.Resume(t.Context())

	if m.gate.TryLock() {
		t.Fatal("the gate is free although an update is running")
	}

	m.docker.mu.Lock()
	updater.running = false
	updater.logs = resultLine(Result{RequestID: testRequest, Outcome: OutcomeSucceeded, OldImageID: testOldImage})
	m.docker.mu.Unlock()

	waitUntil(t, "the result", func() bool { return m.sender.last() != nil })
	if got := m.sender.last(); got.Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_COMPLETED || got.RequestId != testRequest {
		t.Errorf("status = %+v", got)
	}
	waitUntil(t, "the gate", func() bool {
		if m.gate.TryLock() {
			m.gate.Unlock()
			return true
		}
		return false
	})
	if slices.Contains(m.docker.names(), UpdaterContainerName) {
		t.Error("the updater was not removed")
	}
	if !slices.Contains(m.docker.removedImgs, testOldImage) {
		t.Errorf("removed images = %v, want the old image removed after a success", m.docker.removedImgs)
	}
}

func TestResume_WithoutUpdaterDoesNothing(t *testing.T) {
	m := newManagerScenario(t)

	m.manager.Resume(t.Context())

	m.wantGateFree()
	if len(m.sender.phases()) != 0 {
		t.Errorf("phases = %v", m.sender.phases())
	}
}

func TestResume_KeepsTheImageAfterARollback(t *testing.T) {
	m := newManagerScenario(t)
	updater := m.docker.addContainer(container.InspectResponse{
		ID:     "upd",
		Name:   "/" + UpdaterContainerName,
		Config: &container.Config{Labels: map[string]string{UpdaterLabel: testRequest}},
	}, false)
	updater.logs = resultLine(Result{RequestID: testRequest, Outcome: OutcomeRolledBack, Error: "unhealthy", OldImageID: testOldImage})

	m.manager.Resume(t.Context())

	waitUntil(t, "the result", func() bool { return m.sender.last() != nil })
	if got := m.sender.last(); got.Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_ROLLED_BACK || got.ErrorMessage != "unhealthy" {
		t.Errorf("status = %+v", got)
	}
	waitUntil(t, "the updater to be removed", func() bool { return !slices.Contains(m.docker.names(), UpdaterContainerName) })
	if len(m.docker.removedImgs) != 0 {
		t.Errorf("removed images = %v", m.docker.removedImgs)
	}
}

func TestResume_WaitsForTheConnection(t *testing.T) {
	m := newManagerScenario(t)
	m.connected.Store(false)
	updater := m.docker.addContainer(container.InspectResponse{
		ID:     "upd",
		Name:   "/" + UpdaterContainerName,
		Config: &container.Config{Labels: map[string]string{UpdaterLabel: testRequest}},
	}, false)
	updater.logs = resultLine(Result{RequestID: testRequest, Outcome: OutcomeSucceeded})

	m.manager.Resume(t.Context())
	time.Sleep(50 * time.Millisecond)
	if len(m.sender.phases()) != 0 {
		t.Fatal("a status was sent without a connection")
	}
	m.connected.Store(true)

	waitUntil(t, "the result", func() bool { return m.sender.last() != nil })
}

func TestResume_RetriesWhileDockerIsNotReady(t *testing.T) {
	m := newManagerScenario(t)
	updater := m.docker.addContainer(container.InspectResponse{
		ID:     "upd",
		Name:   "/" + UpdaterContainerName,
		Config: &container.Config{Labels: map[string]string{UpdaterLabel: testRequest}},
	}, false)
	updater.logs = resultLine(Result{RequestID: testRequest, Outcome: OutcomeSucceeded})
	m.docker.mu.Lock()
	m.docker.fail["ContainerList"] = errors.New("daemon starting")
	m.docker.mu.Unlock()

	m.manager.Resume(t.Context())
	time.Sleep(20 * time.Millisecond)
	if m.sender.last() != nil {
		t.Fatal("a status was sent before the updater could be found")
	}
	m.docker.mu.Lock()
	delete(m.docker.fail, "ContainerList")
	m.docker.mu.Unlock()

	waitUntil(t, "the result", func() bool { return m.sender.last() != nil })
	if got := m.sender.last(); got.Phase != messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_COMPLETED {
		t.Errorf("status = %+v", got)
	}
}

func TestInstallation_IsDeterminedOnce(t *testing.T) {
	m := newManagerScenario(t)

	first := m.manager.Installation(t.Context())
	second := m.manager.Installation(t.Context())

	if first == nil || first.ImageRef != testRef || second.ImageRef != testRef {
		t.Fatalf("installations = %+v %+v", first, second)
	}
	if got := m.docker.called("ContainerInspect"); len(got) != 1 {
		t.Errorf("inspected %d times, want once", len(got))
	}
}

func TestInstallation_IsRetriedAfterAnError(t *testing.T) {
	m := newManagerScenario(t)
	m.docker.fail["ContainerInspect"] = errors.New("daemon unreachable")

	if got := m.manager.Installation(t.Context()); got != nil {
		t.Fatalf("installation = %+v, want none while the daemon is unreachable", got)
	}
	delete(m.docker.fail, "ContainerInspect")

	if got := m.manager.Installation(t.Context()); got == nil || got.ImageRef != testRef {
		t.Errorf("installation = %+v", got)
	}
}
