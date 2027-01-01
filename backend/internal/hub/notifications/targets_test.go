package notifications

import (
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
)

func TestTargets_ReadableBy(t *testing.T) {
	appID, otherID := "app-1", "app-2"
	oneApp := rbac.New([]models.RolePermission{{Resource: models.ResourceApplication, Action: models.ActionRead, ResourceId: &appID}})
	tests := []struct {
		name         string
		notification models.Notification
		wantDenied   string
	}{
		{"nothing", models.Notification{}, ""},
		{"readable application", models.Notification{Applications: []models.Application{{Id: appID}}}, ""},
		{"other application", models.Notification{Applications: []models.Application{{Id: appID}, {Id: otherID}}}, "application: app-2"},
		{"all applications", models.Notification{AllApplications: true}, "all applications"},
		{"agent", models.Notification{Agents: []models.Agent{{Id: "agent-1"}}}, "agent: agent-1"},
		{"repository", models.Notification{Repositories: []models.Repository{{Id: "repo-1"}}}, "repository: repo-1"},
		{"all repositories", models.Notification{AllRepositories: true}, "all repositorys"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			denied, ok := TargetsOf(&tt.notification).ReadableBy(oneApp)
			if denied != tt.wantDenied || ok != (tt.wantDenied == "") {
				t.Errorf("ReadableBy() = %q, %v, want %q", denied, ok, tt.wantDenied)
			}
			if _, ok := TargetsOf(&tt.notification).ReadableBy(rbac.Admin()); !ok {
				t.Error("expected an admin to read everything")
			}
		})
	}
}
