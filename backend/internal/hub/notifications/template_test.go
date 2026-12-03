package notifications

import (
	"errors"
	"strings"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
)

func TestNormalizeMessageTemplate(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    *string
		wantErr bool
	}{
		{name: "empty means default", raw: "  \n ", want: nil},
		{name: "trimmed", raw: "  {{.Message}} <@&123>  ", want: new("{{.Message}} <@&123>")},
		{name: "conditional mention", raw: "{{.Message}}{{if .Error}} <!here>{{end}}", want: new("{{.Message}}{{if .Error}} <!here>{{end}}")},
		{name: "compares events", raw: `{{if eq .Event "application.deployment.failed"}}<!here> {{end}}{{.Message}}`, want: new(`{{if eq .Event "application.deployment.failed"}}<!here> {{end}}{{.Message}}`)},
		{name: "syntax error", raw: "{{.Message", wantErr: true},
		{name: "unknown field", raw: "{{.Password}}", wantErr: true},
		{name: "unknown function", raw: "{{env \"HOME\"}}", wantErr: true},
		{name: "range", raw: "{{range 1000000000}}{{end}}", wantErr: true},
		{name: "range in if", raw: "{{if .Error}}{{range 10}}x{{end}}{{end}}", wantErr: true},
		{name: "define", raw: `{{define "x"}}a{{end}}{{.Message}}`, wantErr: true},
		{name: "renders empty", raw: "{{if false}}x{{end}}", wantErr: true},
		{name: "too long", raw: strings.Repeat("a", MaxMessageTemplateLength+1), wantErr: true},
		{name: "max length", raw: strings.Repeat("ä", MaxMessageTemplateLength), want: new(strings.Repeat("ä", MaxMessageTemplateLength))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeMessageTemplate(tt.raw, ResourceApplications)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidMessageTemplate) {
					t.Fatalf("expected ErrInvalidMessageTemplate, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Fatalf("expected %v, got %v", tt.want, got)
			}
		})
	}
}

func TestRenderMessageTemplateLimitsOutput(t *testing.T) {
	data := MessageData{Message: strings.Repeat("x", maxRenderedMessageLength)}
	if _, err := RenderMessageTemplate("{{.Message}}{{.Message}}", data); !errors.Is(err, ErrInvalidMessageTemplate) {
		t.Fatalf("expected an error for oversized output, got %v", err)
	}
}

func TestRenderMessage(t *testing.T) {
	data := MessageData{Message: "default", Event: models.NotificationEventAgentOffline, Agent: "edge", Error: "offline"}

	tests := []struct {
		name     string
		template *string
		want     string
		wantErr  bool
	}{
		{name: "no template", template: nil, want: "default"},
		{name: "blank template", template: new("  "), want: "default"},
		{name: "template", template: new("{{.Agent}}: {{.Message}}{{if .Error}} <!here>{{end}}"), want: "edge: default <!here>"},
		{name: "failing template", template: new("{{.Nope}}"), want: "default", wantErr: true},
		{name: "empty output", template: new("{{if false}}x{{end}}"), want: "default", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := renderMessage(tt.template, data)
			if (err != nil) != tt.wantErr {
				t.Fatalf("unexpected error state: %v", err)
			}
			if got != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

func TestTruncateDetail(t *testing.T) {
	short := "short error"
	if got := TruncateDetail(short); got != short {
		t.Errorf("expected short detail unchanged, got %q", got)
	}

	long := strings.Repeat("ä", MaxDetailLength+10)
	if want := strings.Repeat("ä", MaxDetailLength) + "…"; TruncateDetail(long) != want {
		t.Errorf("expected detail truncated to %d runes", MaxDetailLength)
	}
}

func TestMessageTemplateSelectsResource(t *testing.T) {
	notification := &models.Notification{
		ApplicationMessageTemplate: new("app"),
		AgentMessageTemplate:       new("agent"),
	}

	tests := map[Resource]*string{
		ResourceApplications: notification.ApplicationMessageTemplate,
		ResourceAgents:       notification.AgentMessageTemplate,
		ResourceRepositories: nil,
		Resource("users"):    nil,
	}
	for resource, want := range tests {
		if got := MessageTemplate(notification, resource); got != want {
			t.Errorf("%s: expected %v, got %v", resource, want, got)
		}
	}
}

func TestSampleMessageDataMatchesResource(t *testing.T) {
	if data := SampleMessageData(ResourceAgents); data.Agent == "" || data.Application != "" || data.Event != models.NotificationEventAgentOffline {
		t.Errorf("unexpected agent sample data %+v", data)
	}
	if data := SampleMessageData(ResourceRepositories); data.Repository == "" || data.Application != "" || data.Event != models.NotificationEventRepositorySyncFailed {
		t.Errorf("unexpected repository sample data %+v", data)
	}
	if data := SampleMessageData(ResourceApplications); data.Application == "" || data.Agent != "" || data.Event != models.NotificationEventDeploymentFailed {
		t.Errorf("unexpected application sample data %+v", data)
	}
}
