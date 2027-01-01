package mcpserver

import (
	"strings"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
)

func TestGetApplicationHealth_ReturnsIncidents(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	start := time.Now().Add(-4 * time.Hour)
	for _, change := range []models.ApplicationHealthChange{
		{Status: models.Healthy, ChangedAt: start},
		{Status: models.Unhealthy, ChangedAt: start.Add(time.Hour), Services: []models.ServiceHealth{{Name: "db", Status: models.Unhealthy}}},
		{Status: models.Healthy, ChangedAt: start.Add(2 * time.Hour)},
	} {
		change.ApplicationId = app.Id
		if err := db.DB.Create(&change).Error; err != nil {
			t.Fatalf("failed to seed health change: %v", err)
		}
	}

	session := connect(t, testUser(), rbac.Admin())
	var out applicationHealthOutput
	if errText := callTool(t, session, "get_application_health", map[string]any{"applicationId": app.Id}, &out); errText != "" {
		t.Fatalf("get_application_health failed: %s", errText)
	}
	if out.Range != "24h" || out.Current == nil || out.Current.Status != models.Healthy {
		t.Errorf("unexpected health: %+v", out)
	}
	if out.Availability == nil || *out.Availability < 74 || *out.Availability > 76 {
		t.Errorf("availability = %v, want about 75", out.Availability)
	}
	if out.IncidentCount != 1 || len(out.Incidents) != 1 || len(out.Incidents[0].Services) != 1 || out.Incidents[0].Services[0].Name != "db" {
		t.Errorf("unexpected incidents: %+v", out.Incidents)
	}
}

func TestGetApplicationHealth_WithoutHistory(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")

	session := connect(t, testUser(), rbac.Admin())
	var out applicationHealthOutput
	if errText := callTool(t, session, "get_application_health", map[string]any{"applicationId": app.Id, "range": "30d"}, &out); errText != "" {
		t.Fatalf("get_application_health failed: %s", errText)
	}
	if out.Current != nil || out.Availability != nil || len(out.Incidents) != 0 {
		t.Errorf("expected no health data, got %+v", out)
	}

	if errText := callTool(t, session, "get_application_health", map[string]any{"applicationId": app.Id, "range": "1y"}, nil); !strings.Contains(errText, "invalid range") {
		t.Errorf("error = %q, want an invalid range", errText)
	}
}
