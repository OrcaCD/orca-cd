package selfupdate

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/client"
)

const (
	testRef      = "ghcr.io/orcacd/agent:latest"
	testOldImage = "sha256:oldimage"
	testRequest  = "req12345-aaaa-bbbb"
	firstNewID   = "0000000000000000000000000000000000000000000000000000000000000001"
)

type scenario struct {
	t       *testing.T
	docker  *fakeDocker
	compose *fakeCompose
	params  Params
}

func newScenario(t *testing.T) *scenario {
	t.Helper()
	f := newFakeDocker()
	f.images[testOldImage] = imageResult(testOldImage, nil)
	f.images[testImgNew] = imageResult(testImgNew, nil)
	// The reference points to the new image, as the running agent tagged it.
	f.images[testRef] = f.images[testImgNew]

	old := baseContainer()
	old.Image = testOldImage
	f.addContainer(old, true)

	project := ComposeProject{
		Name:        "orca",
		Service:     "agent",
		WorkingDir:  "/srv/orca",
		ConfigFiles: []string{"/srv/orca/compose.yaml"},
	}
	return &scenario{
		t:      t,
		docker: f,
		compose: &fakeCompose{
			docker:  f,
			project: "orca",
			service: types.ServiceConfig{
				Name:  "agent",
				Image: testRef,
				Environment: types.MappingWithEquals{
					"HUB_URL":    new("wss://hub"),
					"AUTH_TOKEN": new("secret"),
					"FROM_SHELL": nil,
				},
				Build: &types.BuildConfig{Context: "."},
			},
		},
		params: Params{
			RequestID:     testRequest,
			Compose:       project,
			ImageRef:      testRef,
			OldImageID:    testOldImage,
			NewImageID:    testImgNew,
			VerifyTimeout: 2 * time.Second,
		},
	}
}

// imageResult is a local image, which has the version label if labels has it.
func imageResult(id string, labels map[string]string) client.ImageInspectResult {
	var result client.ImageInspectResult
	result.ID = id
	result.Config = &dockerspec.DockerOCIImageConfig{}
	result.Config.Env = []string{"PATH=/usr/bin"}
	result.Config.Labels = labels
	return result
}

func (s *scenario) run() Result {
	s.t.Helper()
	u := &Updater{API: s.docker, Compose: s.compose, Params: s.params, PollInterval: time.Millisecond, Out: io.Discard}
	return u.Run(context.Background())
}

// agent returns the container Compose manages for the agent's service.
func (s *scenario) agent() *fakeContainer {
	s.t.Helper()
	s.docker.mu.Lock()
	defer s.docker.mu.Unlock()
	for _, c := range s.docker.containers {
		if c.inspect.Config.Labels[api.ServiceLabel] == "agent" && c.running {
			return c
		}
	}
	return nil
}

func (s *scenario) wantAgentRunning(image string) {
	s.t.Helper()
	agent := s.agent()
	if agent == nil {
		s.t.Fatal("no agent container runs")
	}
	if agent.inspect.Image != image {
		s.t.Errorf("the agent runs %s, want %s", agent.inspect.Image, image)
	}
}

func (s *scenario) wantFailedUntouched(res Result, contains string) {
	s.t.Helper()
	if res.Outcome != OutcomeFailed || !strings.Contains(res.Error, contains) {
		s.t.Fatalf("result = %+v, want a failure containing %q", res, contains)
	}
	if len(s.compose.ups) != 0 {
		s.t.Errorf("Compose recreated the service %d times", len(s.compose.ups))
	}
	if got := s.agent(); got == nil || got.inspect.ID != testOldID {
		s.t.Error("the old agent does not run any more")
	}
	// The tag points to the image that runs again.
	if got := s.docker.called("ImageTag"); !slices.Equal(got, []string{testOldImage + "->" + testRef}) {
		s.t.Errorf("tagged = %v", got)
	}
}

func TestUpdater_Success(t *testing.T) {
	s := newScenario(t)

	res := s.run()

	if res.Outcome != OutcomeSucceeded {
		t.Fatalf("outcome = %q (%s)", res.Outcome, res.Error)
	}
	if res.RequestID != testRequest || res.OldImageID != testOldImage {
		t.Errorf("result = %+v", res)
	}
	agent := s.agent()
	if agent == nil || agent.inspect.ID != firstNewID {
		t.Fatalf("the new agent does not run: %+v", agent)
	}
	s.wantAgentRunning(testImgNew)
	if len(s.docker.containers) != 1 {
		t.Errorf("containers = %v, want only the new agent", s.docker.names())
	}
	if got := s.docker.called("ImageTag"); len(got) != 0 {
		t.Errorf("tagged = %v, the running agent has done it", got)
	}
	if len(s.docker.removedImgs) != 0 {
		t.Errorf("images removed by the updater: %v", s.docker.removedImgs)
	}
}

func TestUpdater_LoadsTheProjectTheAgentWasStartedFrom(t *testing.T) {
	s := newScenario(t)
	s.params.Compose.EnvFiles = []string{"/srv/orca/agent.env"}

	s.run()

	if len(s.compose.loads) == 0 {
		t.Fatal("the project was not loaded")
	}
	got := s.compose.loads[0]
	if got.ProjectName != "orca" || got.WorkingDir != "/srv/orca" ||
		!slices.Equal(got.ConfigPaths, []string{"/srv/orca/compose.yaml"}) ||
		!slices.Equal(got.EnvFiles, []string{"/srv/orca/agent.env"}) ||
		!slices.Equal(got.Services, []string{"agent"}) {
		t.Errorf("load options = %+v", got)
	}
}

func TestUpdater_RecreatesOnlyTheAgentWithTheImageItWasGiven(t *testing.T) {
	s := newScenario(t)

	s.run()

	if len(s.compose.ups) != 1 {
		t.Fatalf("Compose recreated the service %d times", len(s.compose.ups))
	}
	create := s.compose.ups[0].Create
	if !slices.Equal(create.Services, []string{"agent"}) || create.Recreate != api.RecreateForce ||
		create.RecreateDependencies != api.RecreateNever || !create.Inherit || create.RemoveOrphans {
		t.Errorf("create options = %+v", create)
	}
}

func TestUpdater_ComposeDoesNotPullOrBuild(t *testing.T) {
	s := newScenario(t)

	s.run()

	service := s.compose.upServices[0]
	if service.PullPolicy != types.PullPolicyNever || service.Build != nil {
		t.Errorf("pull policy = %q, build = %v, want the local image used as it is", service.PullPolicy, service.Build)
	}
}

func TestUpdater_ComposeFilesMustStillDescribeTheAgent(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(s *scenario)
		want   string
	}{
		{
			name:   "other image",
			mutate: func(s *scenario) { s.compose.service.Image = "ghcr.io/orcacd/agent:1.0.0" },
			want:   "names the image",
		},
		{
			name:   "changed variable",
			mutate: func(s *scenario) { s.compose.service.Environment["HUB_URL"] = new("wss://other") },
			want:   "HUB_URL",
		},
		{
			name:   "variable of the shell that is empty here",
			mutate: func(s *scenario) { s.compose.service.Environment["AUTH_TOKEN"] = new("") },
			want:   "AUTH_TOKEN",
		},
		{
			name:   "new variable",
			mutate: func(s *scenario) { s.compose.service.Environment["NEW"] = new("1") },
			want:   "NEW",
		},
		{
			name:   "project cannot be loaded",
			mutate: func(s *scenario) { s.compose.loadErr = errors.New("env file not found") },
			want:   "env file not found",
		},
		{
			name:   "service is gone",
			mutate: func(s *scenario) { s.compose.service.Name = "other" },
			want:   "no service agent",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newScenario(t)
			tt.mutate(s)

			res := s.run()

			s.wantFailedUntouched(res, tt.want)
			if strings.Contains(res.Error, "secret") {
				t.Errorf("the error leaks a value: %q", res.Error)
			}
		})
	}
}

func TestUpdater_UnsetVariablesOfTheShellAreIgnored(t *testing.T) {
	s := newScenario(t)

	if res := s.run(); res.Outcome != OutcomeSucceeded {
		t.Fatalf("outcome = %q (%s), FROM_SHELL has no value to compare", res.Outcome, res.Error)
	}
}

func TestUpdater_FailureBeforeAnythingChangedLeavesTheOldAgent(t *testing.T) {
	s := newScenario(t)
	s.compose.upHook = func(int) (bool, error) {
		// Compose created the container and could not go on.
		s.docker.mu.Lock()
		leftover := baseContainer()
		leftover.ID = s.docker.newID()
		leftover.Name = "/0123456789ab_orca-agent"
		leftover.Image = testImgNew
		s.docker.mu.Unlock()
		s.docker.addContainer(leftover, false)
		return true, errors.New("network not found")
	}

	res := s.run()

	if res.Outcome != OutcomeFailed || !strings.Contains(res.Error, "network not found") {
		t.Fatalf("result = %+v", res)
	}
	if len(s.compose.ups) != 1 {
		t.Errorf("Compose recreated the service %d times, want no rollback", len(s.compose.ups))
	}
	s.wantAgentRunning(testOldImage)
	if got := s.docker.names(); !slices.Equal(got, []string{"orca-agent"}) {
		t.Errorf("containers = %v, want the unused one removed", got)
	}
	if got := s.docker.called("ImageTag"); !slices.Equal(got, []string{testOldImage + "->" + testRef}) {
		t.Errorf("tagged = %v", got)
	}
}

func assertRolledBack(t *testing.T, s *scenario, res Result) {
	t.Helper()
	if res.Outcome != OutcomeRolledBack {
		t.Fatalf("outcome = %q (%s), want a rollback", res.Outcome, res.Error)
	}
	s.wantAgentRunning(testOldImage)
	if len(s.compose.ups) != 2 {
		t.Fatalf("Compose recreated the service %d times", len(s.compose.ups))
	}
	if got := s.docker.called("ImageTag"); !slices.Equal(got, []string{testOldImage + "->" + testRef}) {
		t.Errorf("tagged = %v, want the reference to point to the old image again", got)
	}
	if s.compose.upImages[1] != testRef {
		t.Errorf("the rollback recreated the service from %q", s.compose.upImages[1])
	}
	if res.OldImageID != testOldImage {
		t.Errorf("old image = %q", res.OldImageID)
	}
}

func TestUpdater_FailureAfterTheOldAgentWasReplacedRollsBack(t *testing.T) {
	s := newScenario(t)
	s.compose.upHook = func(n int) (bool, error) {
		if n > 1 {
			return false, nil
		}
		s.docker.mu.Lock()
		delete(s.docker.containers, testOldID)
		s.docker.mu.Unlock()
		return true, errors.New("could not start the container")
	}

	res := s.run()

	assertRolledBack(t, s, res)
	if !strings.Contains(res.Error, "could not start the container") {
		t.Errorf("error = %q", res.Error)
	}
}

func TestUpdater_UnhealthyAgentRollsBack(t *testing.T) {
	s := newScenario(t)
	s.params.VerifyTimeout = 50 * time.Millisecond
	s.docker.healthExit = 1
	s.compose.afterUp = func(n int, created *fakeContainer) {
		if n == 1 {
			created.logs = "cannot reach the hub"
		} else {
			s.docker.healthExit = 0
		}
	}

	res := s.run()

	assertRolledBack(t, s, res)
	if !strings.Contains(res.Error, "did not become healthy") {
		t.Errorf("error = %q", res.Error)
	}
	if !strings.Contains(res.Log, "cannot reach the hub") {
		t.Errorf("the log of the new agent is missing: %q", res.Log)
	}
}

func TestUpdater_CrashingAgentRollsBackWithoutWaiting(t *testing.T) {
	s := newScenario(t)
	s.params.VerifyTimeout = time.Hour
	s.compose.afterUp = func(n int, created *fakeContainer) {
		if n == 1 {
			created.running = false
			created.exitCode = 3
		}
	}

	start := time.Now()
	res := s.run()

	assertRolledBack(t, s, res)
	if !strings.Contains(res.Error, "exited with code 3") {
		t.Errorf("error = %q", res.Error)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("the updater waited for a container that had exited")
	}
}

func TestUpdater_NeedsTwoHealthChecksInARow(t *testing.T) {
	s := newScenario(t)
	s.docker.healthExits = []int{0, 1, 0, 0}

	res := s.run()

	if res.Outcome != OutcomeSucceeded {
		t.Fatalf("outcome = %q (%s)", res.Outcome, res.Error)
	}
	if got := s.docker.called("ExecCreate"); len(got) != 4 {
		t.Errorf("health checks = %d, want the single success to be forgotten", len(got))
	}
}

func TestUpdater_HealthCheckRunsTheAgentBinary(t *testing.T) {
	s := newScenario(t)

	s.run()

	for _, cmd := range s.docker.execs {
		if !slices.Equal(cmd, []string{"/app/agent", "healthcheck"}) {
			t.Errorf("command = %v", cmd)
		}
	}
}

func TestUpdater_RollbackFailureIsReported(t *testing.T) {
	s := newScenario(t)
	s.params.VerifyTimeout = 50 * time.Millisecond
	s.docker.healthExit = 1
	s.compose.upHook = func(n int) (bool, error) {
		return n > 1, errors.New("daemon went away")
	}

	res := s.run()

	if res.Outcome != OutcomeFailed {
		t.Fatalf("outcome = %q", res.Outcome)
	}
	if !strings.Contains(res.Error, "did not become healthy") || !strings.Contains(res.Error, "daemon went away") {
		t.Errorf("error = %q, want both what went wrong and why restoring failed", res.Error)
	}
}

func TestUpdater_RollbackNeedsTheOldImage(t *testing.T) {
	s := newScenario(t)
	s.params.VerifyTimeout = 50 * time.Millisecond
	s.docker.healthExit = 1
	s.docker.fail["ImageTag"] = errors.New("no such image")

	res := s.run()

	if res.Outcome != OutcomeFailed || !strings.Contains(res.Error, "no such image") {
		t.Fatalf("result = %+v", res)
	}
	if len(s.compose.ups) != 1 {
		t.Errorf("Compose recreated the service %d times, a rollback to the same image is none", len(s.compose.ups))
	}
}

func TestUpdater_ResumesAnInterruptedUpdate(t *testing.T) {
	s := newScenario(t)
	// The updater was interrupted after Compose replaced the container.
	s.docker.replaceService("orca", "agent", testRef)

	res := s.run()

	if res.Outcome != OutcomeSucceeded {
		t.Fatalf("outcome = %q (%s)", res.Outcome, res.Error)
	}
	if len(s.compose.ups) != 0 || len(s.compose.loads) != 0 {
		t.Errorf("recreated %d times, loaded %d times, want the new agent only verified", len(s.compose.ups), len(s.compose.loads))
	}
}

func TestUpdater_RollsBackAnInterruptedUpdateThatIsUnhealthy(t *testing.T) {
	s := newScenario(t)
	s.params.VerifyTimeout = 50 * time.Millisecond
	s.docker.replaceService("orca", "agent", testRef)
	s.docker.healthExit = 1
	s.compose.afterUp = func(int, *fakeContainer) { s.docker.healthExit = 0 }

	res := s.run()

	if res.Outcome != OutcomeRolledBack {
		t.Fatalf("outcome = %q (%s)", res.Outcome, res.Error)
	}
	s.wantAgentRunning(testOldImage)
	if len(s.compose.ups) != 1 {
		t.Errorf("Compose recreated the service %d times", len(s.compose.ups))
	}
}

func TestUpdater_AgentContainer(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(s *scenario)
		want   string
	}{
		{
			name:   "missing",
			mutate: func(s *scenario) { delete(s.docker.containers, testOldID) },
			want:   "no container for the service",
		},
		{
			name:   "other image",
			mutate: func(s *scenario) { s.docker.containers[testOldID].inspect.Image = "sha256:other" },
			want:   "neither the old nor the new",
		},
		{
			name: "two running",
			mutate: func(s *scenario) {
				extra := baseContainer()
				extra.ID, extra.Name = "extra", "/orca-agent-2"
				s.docker.addContainer(extra, true)
			},
			want: "runs 2 containers",
		},
		{
			name:   "docker unreachable",
			mutate: func(s *scenario) { s.docker.fail["ContainerList"] = errors.New("daemon unreachable") },
			want:   "daemon unreachable",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newScenario(t)
			tt.mutate(s)

			res := s.run()

			if res.Outcome != OutcomeFailed || !strings.Contains(res.Error, tt.want) {
				t.Errorf("result = %+v, want a failure containing %q", res, tt.want)
			}
			if len(s.compose.ups) != 0 {
				t.Error("Compose recreated the service")
			}
		})
	}
}

func TestUpdater_IgnoresStoppedLeftoversOfAnEarlierAttempt(t *testing.T) {
	s := newScenario(t)
	leftover := baseContainer()
	leftover.ID, leftover.Name, leftover.Image = "leftover", "/0123456789ab_orca-agent", testImgNew
	s.docker.addContainer(leftover, false)

	if res := s.run(); res.Outcome != OutcomeSucceeded {
		t.Fatalf("outcome = %q (%s)", res.Outcome, res.Error)
	}
}
