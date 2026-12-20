package selfupdate

import (
	"errors"
	"testing"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/rs/zerolog"
)

func newTestReporter(s *scenario) *Reporter {
	image := s.docker.images[testOldImage]
	image.RepoDigests = []string{"ghcr.io/orcacd/agent@sha256:abc"}
	s.docker.images[testOldImage] = image
	return NewReporter(ReporterConfig{API: s.docker, ReadFile: agentCgroup, Log: zerolog.Nop()})
}

func TestReporter_ReportsTheInstallationOnce(t *testing.T) {
	s := newScenario(t)
	reporter := newTestReporter(s)

	first := reporter.Installation(t.Context())
	second := reporter.Installation(t.Context())

	if first == nil || first.ImageRef != testRef || first.Blocker != messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_UNSPECIFIED {
		t.Fatalf("installation = %+v", first)
	}
	if second == nil || second.ImageRef != testRef {
		t.Errorf("second = %+v", second)
	}
	if n := len(s.docker.called("ContainerInspect")); n != 1 {
		t.Errorf("container inspected %d times, want once", n)
	}
}

func TestReporter_RetriesAfterDockerFailed(t *testing.T) {
	s := newScenario(t)
	reporter := newTestReporter(s)
	s.docker.fail["ContainerInspect"] = errors.New("daemon unreachable")

	if got := reporter.Installation(t.Context()); got != nil {
		t.Fatalf("installation = %+v, want nil", got)
	}

	delete(s.docker.fail, "ContainerInspect")
	if got := reporter.Installation(t.Context()); got == nil || got.ImageRef != testRef {
		t.Errorf("installation = %+v", got)
	}
}

func TestReporter_ReportsDisabled(t *testing.T) {
	s := newScenario(t)
	reporter := newTestReporter(s)
	reporter.cfg.Disabled = true

	got := reporter.Installation(t.Context())

	if got == nil || got.Blocker != messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_DISABLED {
		t.Errorf("installation = %+v", got)
	}
}
