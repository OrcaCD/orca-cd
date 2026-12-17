package applications

import (
	"context"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"gorm.io/gorm"
)

// ListSummaries loads only the fields used by the REST and MCP lists. Selecting
// full rows would decrypt every application's deployment files on each refresh.
func ListSummaries(ctx context.Context, perms *rbac.Permissions) ([]models.Application, error) {
	return gorm.G[models.Application](db.DB).
		Scopes(perms.Scope(models.ResourceApplication, models.ActionRead, "id")).
		Select("id", "name", "icon", "repository_id", "agent_id", "sync_status", "health_status",
			"catch_up_pending", "branch", "commit", "path", "last_synced_at", "last_sync_error",
			"rolled_back_at", "rolled_back_commit", "auto_sync_paused").
		Preload("Repository", func(q gorm.PreloadBuilder) error {
			q.Select("id", "name")
			return nil
		}).
		Preload("Agent", func(q gorm.PreloadBuilder) error {
			q.Select("id", "name", "status")
			return nil
		}).
		Order("created_at ASC").
		Find(ctx)
}
