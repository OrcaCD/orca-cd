package agent

import (
	"context"
	"os"
	"sync"
	"sync/atomic"

	"github.com/OrcaCD/orca-cd/internal/agent/docker"
	"github.com/OrcaCD/orca-cd/internal/agent/selfupdate"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/version"
	"github.com/docker/cli/cli/command"
)

// maintenanceGate blocks work that changes containers during an update
var maintenanceGate sync.RWMutex

var selfUpdater atomic.Pointer[selfupdate.Manager]

func newSelfUpdater(cfg Config, dockerClient *docker.Client, sender outboundSender, connected func() bool) *selfupdate.Manager {
	cli := dockerClient.CLI()
	return selfupdate.NewManager(selfupdate.Config{
		API:       cli.Client(),
		Gate:      &maintenanceGate,
		Sender:    sender,
		Connected: connected,
		RegistryAuth: func(ref string) (string, error) {
			return command.RetrieveAuthTokenFromImage(cli.ConfigFile(), ref)
		},
		ReadFile: os.ReadFile,
		Disabled: cfg.DisableSelfUpdate,
		Version:  version.Version,
		Log:      Log,
	})
}

func handleAgentUpdateRequest(ctx context.Context, req *messages.AgentUpdateRequest) {
	updater := selfUpdater.Load()
	if updater == nil {
		Log.Warn().Str("request_id", req.RequestId).Msg("ignoring an update request, the agent can't update itself")
		return
	}
	go updater.Handle(ctx, req)
}
