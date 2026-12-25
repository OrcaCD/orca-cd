package notifications

import (
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
)

// Targets are the resources a notification tells about.
type Targets struct {
	AllApplications, AllAgents, AllRepositories bool
	ApplicationIds, AgentIds, RepositoryIds     []string
}

// TargetsOf returns the targets of a notification, which must have its
// resources loaded.
func TargetsOf(notification *models.Notification) Targets {
	targets := Targets{
		AllApplications: notification.AllApplications,
		AllAgents:       notification.AllAgents,
		AllRepositories: notification.AllRepositories,
	}
	for i := range notification.Applications {
		targets.ApplicationIds = append(targets.ApplicationIds, notification.Applications[i].Id)
	}
	for i := range notification.Agents {
		targets.AgentIds = append(targets.AgentIds, notification.Agents[i].Id)
	}
	for i := range notification.Repositories {
		targets.RepositoryIds = append(targets.RepositoryIds, notification.Repositories[i].Id)
	}
	return targets
}

// ReadableBy checks that the user can read every target, and otherwise returns
// the first one they can't.
func (t Targets) ReadableBy(perms *rbac.Permissions) (string, bool) {
	for _, target := range []struct {
		resource models.PermissionResource
		all      bool
		ids      []string
	}{
		{models.ResourceApplication, t.AllApplications, t.ApplicationIds},
		{models.ResourceAgent, t.AllAgents, t.AgentIds},
		{models.ResourceRepository, t.AllRepositories, t.RepositoryIds},
	} {
		if target.all {
			if !perms.CanAll(target.resource, models.ActionRead) {
				return "all " + string(target.resource) + "s", false
			}
			continue
		}
		for _, id := range target.ids {
			if !perms.Can(target.resource, models.ActionRead, id) {
				return string(target.resource) + ": " + id, false
			}
		}
	}
	return "", true
}
