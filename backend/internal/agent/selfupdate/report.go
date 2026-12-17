package selfupdate

import (
	"context"
	"sync"
	"time"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/rs/zerolog"
)

const installationTimeout = 5 * time.Second

type ReporterConfig struct {
	API      API
	ReadFile func(string) ([]byte, error)
	Disabled bool
	Log      zerolog.Logger
}

type Reporter struct {
	cfg ReporterConfig

	mu           sync.Mutex
	installation *Installation
}

func NewReporter(cfg ReporterConfig) *Reporter {
	return &Reporter{cfg: cfg}
}

func (r *Reporter) Installation(ctx context.Context) *messages.AgentInstallation {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.installation != nil {
		return r.installation.Message()
	}

	ctx, cancel := context.WithTimeout(ctx, installationTimeout)
	defer cancel()
	installation, err := Preflight(ctx, r.cfg.API, r.cfg.ReadFile, r.cfg.Disabled)
	if err != nil {
		r.cfg.Log.Debug().Err(err).Msg("could not determine how the agent is installed")
		return nil
	}
	r.installation = &installation
	return installation.Message()
}
