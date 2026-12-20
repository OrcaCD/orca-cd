package selfupdate

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/moby/moby/client"
)

func TestUpdater_HealthCheckThatCannotRunIsUnhealthy(t *testing.T) {
	for _, method := range []string{"ExecCreate", "ExecStart", "ExecInspect"} {
		t.Run(method, func(t *testing.T) {
			s := newScenario(t)
			s.params.VerifyTimeout = 50 * time.Millisecond
			s.docker.fail[method] = errors.New("exec refused")

			res := s.run()

			assertRolledBack(t, s, res)
			if !strings.Contains(res.Error, "did not become healthy") {
				t.Errorf("error = %q", res.Error)
			}
		})
	}
}

func TestUpdater_HealthCheckUsesTheEntrypointOfTheContainer(t *testing.T) {
	s := newScenario(t)
	s.compose.afterUp = func(_ int, created *fakeContainer) {
		created.inspect.Config.Entrypoint = []string{"/custom/agent"}
	}

	s.run()

	if len(s.docker.execs) == 0 {
		t.Fatal("no health check ran")
	}
	for _, cmd := range s.docker.execs {
		if !slices.Equal(cmd, []string{"/custom/agent", "healthcheck"}) {
			t.Errorf("command = %v", cmd)
		}
	}
}

func TestUpdater_NewAgentThatCannotBeInspectedRollsBack(t *testing.T) {
	tests := []struct {
		name    string
		afterUp func(s *scenario, created *fakeContainer)
		want    string
	}{
		{
			name: "container is gone",
			afterUp: func(s *scenario, created *fakeContainer) {
				s.docker.mu.Lock()
				defer s.docker.mu.Unlock()
				delete(s.docker.containers, created.inspect.ID)
			},
			want: "no container for the service",
		},
		{
			name:    "container runs another image",
			afterUp: func(_ *scenario, created *fakeContainer) { created.inspect.Image = "sha256:other" },
			want:    "not the new one",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newScenario(t)
			s.compose.afterUp = func(n int, created *fakeContainer) {
				if n == 1 {
					tt.afterUp(s, created)
				}
			}

			res := s.run()

			assertRolledBack(t, s, res)
			if !strings.Contains(res.Error, tt.want) {
				t.Errorf("error = %q, want %q", res.Error, tt.want)
			}
		})
	}
}

func TestUpdater_CancelledWhileWaitingRollsBack(t *testing.T) {
	s := newScenario(t)
	s.params.VerifyTimeout = time.Hour
	s.docker.healthExit = 1
	u := &Updater{API: s.docker, Compose: s.compose, Params: s.params, PollInterval: time.Hour, Out: io.Discard}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	res := u.Run(ctx)

	assertRolledBack(t, s, res)
	if !strings.Contains(res.Error, context.DeadlineExceeded.Error()) {
		t.Errorf("error = %q", res.Error)
	}
}

func TestUpdater_FailedRollbackIsReported(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(s *scenario)
		want   string
	}{
		{
			name: "project cannot be loaded again",
			mutate: func(s *scenario) {
				s.compose.afterUp = func(n int, _ *fakeContainer) {
					if n == 1 {
						s.compose.loadErr = errors.New("env file gone")
					}
				}
			},
			want: "env file gone",
		},
		{
			name: "recreating does nothing",
			mutate: func(s *scenario) {
				s.compose.upHook = func(n int) (bool, error) { return n > 1, nil }
			},
			want: "does not run the old image",
		},
		{
			name: "no agent container is left",
			mutate: func(s *scenario) {
				s.compose.upHook = func(n int) (bool, error) {
					if n == 1 {
						return false, nil
					}
					s.docker.mu.Lock()
					defer s.docker.mu.Unlock()
					clear(s.docker.containers)
					return true, nil
				}
			},
			want: "no container for the service",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newScenario(t)
			s.params.VerifyTimeout = 50 * time.Millisecond
			s.docker.healthExit = 1
			tt.mutate(s)

			res := s.run()

			if res.Outcome != OutcomeFailed {
				t.Fatalf("outcome = %q (%s)", res.Outcome, res.Error)
			}
			if !strings.Contains(res.Error, "restoring the old agent failed") || !strings.Contains(res.Error, tt.want) {
				t.Errorf("error = %q, want the rollback failure %q", res.Error, tt.want)
			}
		})
	}
}

func TestUpdater_FailureBeforeAnythingChangedStillReportsTheCause(t *testing.T) {
	t.Run("tag cannot be restored", func(t *testing.T) {
		s := newScenario(t)
		s.compose.upHook = func(int) (bool, error) { return true, errors.New("network not found") }
		s.docker.fail["ImageTag"] = errors.New("no such image")

		res := s.run()

		if res.Outcome != OutcomeFailed || !strings.Contains(res.Error, "network not found") {
			t.Fatalf("result = %+v", res)
		}
		s.wantAgentRunning(testOldImage)
	})

	t.Run("unused container cannot be removed", func(t *testing.T) {
		s := newScenario(t)
		s.compose.upHook = func(int) (bool, error) {
			leftover := baseContainer()
			leftover.ID, leftover.Name, leftover.Image = "leftover", "/0123456789ab_orca-agent", testImgNew
			s.docker.addContainer(leftover, false)
			return true, errors.New("network not found")
		}
		s.docker.fail["ContainerRemove"] = errors.New("busy")

		res := s.run()

		if res.Outcome != OutcomeFailed || !strings.Contains(res.Error, "network not found") {
			t.Fatalf("result = %+v", res)
		}
		s.wantAgentRunning(testOldImage)
	})
}

func TestUpdater_AgentContainerNeedsToBeInspectable(t *testing.T) {
	s := newScenario(t)
	s.docker.fail["ContainerInspect"] = errors.New("daemon unreachable")

	res := s.run()

	if res.Outcome != OutcomeFailed || !strings.Contains(res.Error, "inspect the agent container") {
		t.Fatalf("result = %+v", res)
	}
}

func TestUpdater_WritesToStdoutByDefault(t *testing.T) {
	if (&Updater{}).logger() == nil {
		t.Fatal("no logger")
	}
}

type rawLogsAPI struct {
	API
	stream io.ReadCloser
	err    error
}

func (r rawLogsAPI) ContainerLogs(context.Context, string, client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.stream, nil
}

func TestReadLogs(t *testing.T) {
	tests := []struct {
		name string
		api  rawLogsAPI
		want string
	}{
		{
			name: "container has a TTY",
			api:  rawLogsAPI{stream: io.NopCloser(strings.NewReader("plain output\n"))},
			want: "plain output\n",
		},
		{
			name: "logs are unavailable",
			api:  rawLogsAPI{err: errors.New("no such container")},
		},
		{
			name: "stream breaks before any output",
			api:  rawLogsAPI{stream: io.NopCloser(iotest.ErrReader(errors.New("connection reset")))},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := readLogs(context.Background(), tt.api, "id", 10); got != tt.want {
				t.Errorf("logs = %q, want %q", got, tt.want)
			}
		})
	}
}
