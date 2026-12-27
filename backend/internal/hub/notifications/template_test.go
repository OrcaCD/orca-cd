package notifications

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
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
		{name: "unknown field in a branch the sample does not run", raw: `{{if eq .Event "application.deployment.succeeded"}}{{.Nope}}{{end}}{{.Message}}`, wantErr: true},
		{name: "method on a field", raw: `{{.Event.IsValid}}`, wantErr: true},
		{name: "field inside with", raw: `{{with .Error}}{{.Message}}{{end}}`, wantErr: true},
		{name: "field in with else", raw: `{{with .Error}}{{.}}{{else}}{{.Message}}{{end}}`, want: new(`{{with .Error}}{{.}}{{else}}{{.Message}}{{end}}`)},
		{name: "only for successful events", raw: `{{if not .Error}}✅ {{.Application}} deployed{{end}}`, want: new(`{{if not .Error}}✅ {{.Application}} deployed{{end}}`)},
		{name: "only for another event", raw: `{{if eq .Event "application.deployment.succeeded"}}{{.Application}} deployed{{end}}`, want: new(`{{if eq .Event "application.deployment.succeeded"}}{{.Application}} deployed{{end}}`)},
		{name: "else if and with", raw: `{{if eq .Event "agent.offline"}}down{{else if .Error}}{{with .Error}}{{.}}{{end}}{{else}}{{.Message}}{{end}}`, want: new(`{{if eq .Event "agent.offline"}}down{{else if .Error}}{{with .Error}}{{.}}{{end}}{{else}}{{.Message}}{{end}}`)},
		{name: "allowed functions", raw: `{{if and (ne .Error "") (not (eq .Event "x"))}}<!here> {{end}}{{.Message}}`, want: new(`{{if and (ne .Error "") (not (eq .Event "x"))}}<!here> {{end}}{{.Message}}`)},
		{name: "printf", raw: `{{printf "%999999d" 1}}`, wantErr: true},
		{name: "memory blowup through variables", raw: `{{$a := printf "%999999d" 1}}{{$b := printf "%s%s%s%s%s%s%s%s%s%s" $a $a $a $a $a $a $a $a $a $a}}{{$c := printf "%s%s%s%s%s%s%s%s%s%s" $b $b $b $b $b $b $b $b $b $b}}{{.Message}}`, wantErr: true},
		{name: "variable", raw: `{{$m := .Message}}{{.Message}}`, wantErr: true},
		{name: "root variable", raw: `{{$.Message}}`, wantErr: true},
		{name: "len", raw: `{{len .Message}}`, wantErr: true},
		{name: "function in a pipeline", raw: `{{.Message | print}}`, wantErr: true},
		{name: "function in a condition", raw: `{{if index .Message 0}}x{{end}}{{.Message}}`, wantErr: true},
		{name: "function in a nested pipeline", raw: "{{if and .Error (printf \"x\")}}x{{end}}{{.Message}}", wantErr: true},
		{name: "method chain on a pipeline", raw: "{{(.Message).Foo}}", wantErr: true},
		{name: "nil", raw: "{{if eq .Error nil}}x{{end}}{{.Message}}", wantErr: true},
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
		ApplicationMessageTemplate: new(crypto.EncryptedString("app")),
		AgentMessageTemplate:       new(crypto.EncryptedString("agent")),
	}

	tests := map[Resource]string{
		ResourceApplications: "app",
		ResourceAgents:       "agent",
		ResourceRepositories: "",
		Resource("users"):    "",
	}
	for resource, want := range tests {
		got := MessageTemplate(notification, resource)
		if want == "" {
			if got != nil {
				t.Errorf("%s: expected no template, got %q", resource, *got)
			}
			continue
		}
		if got == nil || *got != want {
			t.Errorf("%s: expected %q, got %v", resource, want, got)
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

func TestResourceIsValid(t *testing.T) {
	for _, resource := range Resources {
		if !resource.IsValid() {
			t.Errorf("expected %q to be valid", resource)
		}
	}
	for _, resource := range []Resource{"", "users", "application"} {
		if resource.IsValid() {
			t.Errorf("expected %q to be invalid", resource)
		}
	}
}

func TestPreviewMessageTemplate(t *testing.T) {
	previews, err := PreviewMessageTemplate("{{if .Error}}{{.Agent}} failed: {{.Error}}{{end}}", ResourceAgents)
	if err != nil {
		t.Fatalf("PreviewMessageTemplate() error = %v", err)
	}
	want := []MessagePreview{
		{Event: models.NotificationEventAgentOffline, Message: "example-agent failed: offline"},
		{Event: models.NotificationEventAgentOnline, Message: DefaultTestNotificationMessage, Default: true},
	}
	if !slices.Equal(previews, want) {
		t.Errorf("previews = %+v, want %+v", previews, want)
	}

	if _, err := PreviewMessageTemplate("{{.Unknown}}", ResourceAgents); !errors.Is(err, ErrInvalidMessageTemplate) {
		t.Errorf("error = %v, want an invalid template", err)
	}
}

func TestApplyMessageTemplates(t *testing.T) {
	newNotification := func() *models.Notification {
		return &models.Notification{
			ApplicationMessageTemplate: new(crypto.EncryptedString("old {{.Application}}")),
			AgentMessageTemplate:       new(crypto.EncryptedString("old {{.Agent}}")),
			RepositoryMessageTemplate:  new(crypto.EncryptedString("old {{.Repository}}")),
		}
	}

	notification := newNotification()
	columns, err := ApplyMessageTemplates(notification, MessageTemplates{Applications: new(" new {{.Application}} "), Agents: new("")})
	if err != nil {
		t.Fatalf("ApplyMessageTemplates() error = %v", err)
	}
	if want := []any{"application_message_template", "agent_message_template"}; !slices.Equal(columns, want) {
		t.Errorf("columns = %v, want %v", columns, want)
	}
	if got := notification.ApplicationMessageTemplate; got == nil || got.String() != "new {{.Application}}" {
		t.Errorf("application template = %v, want the trimmed new one", got)
	}
	if notification.AgentMessageTemplate != nil {
		t.Errorf("agent template = %q, want it reset", notification.AgentMessageTemplate.String())
	}
	if got := notification.RepositoryMessageTemplate; got == nil || got.String() != "old {{.Repository}}" {
		t.Errorf("repository template = %v, want it kept", got)
	}

	notification = newNotification()
	columns, err = ApplyMessageTemplates(notification, MessageTemplates{Repositories: new("{{.Nope}}")})
	if !errors.Is(err, ErrInvalidMessageTemplate) || !strings.HasPrefix(err.Error(), "repositories: ") || columns != nil {
		t.Errorf("ApplyMessageTemplates() = %v, %v, want an error naming the resource", columns, err)
	}
	if got := notification.RepositoryMessageTemplate; got == nil || got.String() != "old {{.Repository}}" {
		t.Errorf("repository template = %v, want it kept after an error", got)
	}
}

func TestTestMessage(t *testing.T) {
	notification := &models.Notification{ApplicationMessageTemplate: new(crypto.EncryptedString("stored {{.Application}}"))}
	tests := []struct {
		name     string
		resource Resource
		draft    *string
		want     string
		wantErr  error
	}{
		{"stored template", ResourceApplications, nil, "stored example-app", nil},
		{"draft replaces the stored template", ResourceApplications, new("draft {{.Application}}"), "draft example-app", nil},
		{"empty draft means the default text", ResourceApplications, new(""), "", nil},
		{"no template means the default text", ResourceAgents, nil, "", nil},
		{"invalid draft", ResourceApplications, new("{{.Nope}}"), "", ErrInvalidMessageTemplate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := TestMessage(notification, tt.resource, tt.draft)
			if got != tt.want || !errors.Is(err, tt.wantErr) {
				t.Errorf("TestMessage() = %q, %v, want %q, %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}
