package agent

import (
	"os"
	"sync/atomic"

	"github.com/OrcaCD/orca-cd/internal/agent/docker"
	"github.com/OrcaCD/orca-cd/internal/agent/selfupdate"
)

// installationReporter is nil until Run has set it up.
var installationReporter atomic.Pointer[selfupdate.Reporter]

func newInstallationReporter(cfg Config, dockerClient *docker.Client) *selfupdate.Reporter {
	return selfupdate.NewReporter(selfupdate.ReporterConfig{
		API:      dockerClient.CLI().Client(),
		ReadFile: os.ReadFile,
		Disabled: cfg.DisableSelfUpdate,
		Log:      Log,
	})
}
