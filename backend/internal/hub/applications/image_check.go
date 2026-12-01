package applications

import (
	"context"
	"sync"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/releaseage"
	hubws "github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
)

// imageCheckInterval limits how often an application's images are checked on
// request, as every check queries the registries.
const imageCheckInterval = time.Minute

var (
	imageChecksMu sync.Mutex
	// lastImageChecks holds when the images of an application were last
	// checked on request, by application ID.
	lastImageChecks = map[string]time.Time{}
)

// RequestImageCheck asks the agent to compare the images of the application
// with their registries without pulling them, so its upcoming updates are known
// before the first image pull. It reports whether a check is underway, which
// includes one requested less than imageCheckInterval ago.
func RequestImageCheck(ctx context.Context, app *models.Application) bool {
	if hubws.DefaultHub == nil {
		return false
	}
	// Older agents don't know the request, so their applications wait for the first image pull.
	if !hubws.DefaultHub.HasCapability(app.AgentId, hubws.CapabilityImageCheck) {
		return false
	}

	imageChecksMu.Lock()
	defer imageChecksMu.Unlock()
	now := time.Now()
	if last, ok := lastImageChecks[app.Id]; ok && now.Sub(last) < imageCheckInterval {
		return true
	}

	global, err := releaseage.Global(ctx)
	if err != nil {
		Log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to load the global release age settings")
		return false
	}
	sent := hubws.DefaultHub.Send(app.AgentId, &messages.ServerMessage{
		Payload: &messages.ServerMessage_ImageCheckRequest{
			ImageCheckRequest: &messages.ImageCheckRequest{
				ApplicationId:   app.Id,
				ApplicationName: app.Name.String(),
				ReleaseAge:      releaseage.Policy(app, global),
			},
		},
	})
	if !sent {
		return false
	}

	for id, last := range lastImageChecks {
		if now.Sub(last) >= imageCheckInterval {
			delete(lastImageChecks, id)
		}
	}
	lastImageChecks[app.Id] = now
	return true
}
