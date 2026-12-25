package notifications

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"text/template"
	"text/template/parse"
	"unicode/utf8"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
)

const MaxMessageTemplateLength = 2000

const maxRenderedMessageLength = 8000

var (
	ErrInvalidMessageTemplate = errors.New("invalid message template")
	errRenderedMessageTooLong = errors.New("rendered message is too long")
)

type MessageData struct {
	Message     string
	Event       models.NotificationEvent
	Application string
	Agent       string
	Repository  string
	Commit      string
	Error       string
	URL         string
}

var (
	appURLMu sync.RWMutex
	appURL   string
)

func SetAppURL(rawURL string) {
	appURLMu.Lock()
	defer appURLMu.Unlock()
	appURL = strings.TrimRight(rawURL, "/")
}

func resourceURL(path string) string {
	appURLMu.RLock()
	defer appURLMu.RUnlock()
	if appURL == "" {
		return ""
	}
	return appURL + path
}

type Resource string

const (
	ResourceApplications Resource = "applications"
	ResourceAgents       Resource = "agents"
	ResourceRepositories Resource = "repositories"
)

var Resources = []Resource{ResourceApplications, ResourceAgents, ResourceRepositories}

func (r Resource) IsValid() bool {
	return slices.Contains(Resources, r)
}

func MessageTemplate(notification *models.Notification, resource Resource) *string {
	var stored *crypto.EncryptedString
	switch resource {
	case ResourceApplications:
		stored = notification.ApplicationMessageTemplate
	case ResourceAgents:
		stored = notification.AgentMessageTemplate
	case ResourceRepositories:
		stored = notification.RepositoryMessageTemplate
	}
	if stored == nil {
		return nil
	}
	messageTemplate := stored.String()
	return &messageTemplate
}

// MessageTemplates are changes to the templates of a notification. A nil
// template is kept, an empty one is reset to the default text.
type MessageTemplates struct {
	Applications *string
	Agents       *string
	Repositories *string
}

// ApplyMessageTemplates validates the templates and sets them on the
// notification. It returns the columns that changed.
func ApplyMessageTemplates(notification *models.Notification, templates MessageTemplates) ([]any, error) {
	entries := []struct {
		resource Resource
		raw      *string
		target   **crypto.EncryptedString
		column   string
	}{
		{ResourceApplications, templates.Applications, &notification.ApplicationMessageTemplate, "application_message_template"},
		{ResourceAgents, templates.Agents, &notification.AgentMessageTemplate, "agent_message_template"},
		{ResourceRepositories, templates.Repositories, &notification.RepositoryMessageTemplate, "repository_message_template"},
	}

	var columns []any
	for _, entry := range entries {
		if entry.raw == nil {
			continue
		}
		normalized, err := NormalizeMessageTemplate(*entry.raw, entry.resource)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.resource, err)
		}
		*entry.target = nil
		if normalized != nil {
			*entry.target = new(crypto.EncryptedString(*normalized))
		}
		columns = append(columns, entry.column)
	}
	return columns, nil
}

// TestMessage renders the stored template of a resource type with sample data,
// or the given one so it can be tried before saving. It is empty for the
// default text.
func TestMessage(notification *models.Notification, resource Resource, messageTemplate *string) (string, error) {
	selected := MessageTemplate(notification, resource)
	if messageTemplate != nil {
		normalized, err := NormalizeMessageTemplate(*messageTemplate, resource)
		if err != nil {
			return "", err
		}
		selected = normalized
	}
	if selected == nil {
		return "", nil
	}
	return RenderMessageTemplate(*selected, SampleMessageData(resource))
}

type MessagePreview struct {
	Event   models.NotificationEvent
	Message string
	// Default is set when the template renders nothing for the event, which
	// then gets the default text.
	Default bool
}

// PreviewMessageTemplate renders a template with sample data for every event
// of a resource type.
func PreviewMessageTemplate(raw string, resource Resource) ([]MessagePreview, error) {
	messageTemplate, err := NormalizeMessageTemplate(raw, resource)
	if err != nil {
		return nil, err
	}
	samples := sampleEventData(resource)
	previews := make([]MessagePreview, 0, len(samples))
	for _, data := range samples {
		message := ""
		if messageTemplate != nil {
			if message, err = RenderMessageTemplate(*messageTemplate, data); err != nil {
				return nil, err
			}
		}
		preview := MessagePreview{Event: data.Event, Message: message}
		if strings.TrimSpace(message) == "" {
			preview.Message, preview.Default = data.Message, true
		}
		previews = append(previews, preview)
	}
	return previews, nil
}

func SampleMessageData(resource Resource) MessageData {
	switch resource {
	case ResourceAgents:
		return MessageData{
			Message: DefaultTestNotificationMessage,
			Event:   models.NotificationEventAgentOffline,
			Agent:   "example-agent",
			Error:   "offline",
			URL:     resourceURL("/agents"),
		}
	case ResourceRepositories:
		return MessageData{
			Message:    DefaultTestNotificationMessage,
			Event:      models.NotificationEventRepositorySyncFailed,
			Repository: "example-repository",
			Error:      "example error",
			URL:        resourceURL("/repositories"),
		}
	default:
		return MessageData{
			Message:     DefaultTestNotificationMessage,
			Event:       models.NotificationEventDeploymentFailed,
			Application: "example-app",
			Commit:      "1a2b3c4",
			Error:       "example error",
			URL:         resourceURL("/applications"),
		}
	}
}

func NormalizeMessageTemplate(raw string, resource Resource) (*string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(trimmed) > MaxMessageTemplateLength {
		return nil, fmt.Errorf("%w: must be at most %d characters", ErrInvalidMessageTemplate, MaxMessageTemplateLength)
	}

	empty := true
	for _, data := range sampleEventData(resource) {
		rendered, err := RenderMessageTemplate(trimmed, data)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(rendered) != "" {
			empty = false
		}
	}
	if empty {
		return nil, fmt.Errorf("%w: renders an empty message for every event", ErrInvalidMessageTemplate)
	}

	return &trimmed, nil
}

func sampleEventData(resource Resource) []MessageData {
	sample := SampleMessageData(resource)
	prefix := strings.SplitN(string(sample.Event), ".", 2)[0] + "."

	var samples []MessageData
	for _, event := range models.NotificationEvents {
		if !strings.HasPrefix(string(event), prefix) {
			continue
		}
		data := sample
		data.Event = event
		if !isFailureEvent(event) {
			data.Error = ""
		}
		samples = append(samples, data)
	}
	return samples
}

func isFailureEvent(event models.NotificationEvent) bool {
	name := string(event)
	return strings.HasSuffix(name, ".failed") || strings.HasSuffix(name, ".unhealthy") || strings.HasSuffix(name, ".offline")
}

func RenderMessageTemplate(text string, data MessageData) (string, error) {
	tmpl, err := template.New("message").Option("missingkey=error").Parse(text)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidMessageTemplate, err)
	}
	if err := checkTemplateNodes(tmpl); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidMessageTemplate, err)
	}

	var out limitedBuilder
	if err := tmpl.Execute(&out, data); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidMessageTemplate, err)
	}

	return out.String(), nil
}

// allowedTemplateFuncs are the only functions a template may call. Others, such
// as printf or slice, could build large strings in variables that never reach
// the output and its size limit.
var allowedTemplateFuncs = map[string]bool{"eq": true, "ne": true, "and": true, "or": true, "not": true}

var messageDataFields = func() map[string]bool {
	fields := map[string]bool{}
	for field := range reflect.TypeFor[MessageData]().Fields() {
		fields[field.Name] = true
	}
	return fields
}()

// checkTemplateNodes only lets through text, fields, constants, if/else/with and
// the allowed functions. Everything else, including variables and loops, is
// rejected, so rendering stays cheap. Fields are checked here as well, so a typo
// is found even in a branch the sample data does not run.
func checkTemplateNodes(tmpl *template.Template) error {
	if len(tmpl.Templates()) > 1 {
		return errors.New("define and block are not supported")
	}
	if tmpl.Tree == nil {
		return nil
	}
	return walkTemplateNode(tmpl.Root, false)
}

func walkTemplateNode(node parse.Node, inWith bool) error {
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return nil
		}
		for _, child := range n.Nodes {
			if err := walkTemplateNode(child, inWith); err != nil {
				return err
			}
		}
	case *parse.TextNode, *parse.CommentNode:
	case *parse.ActionNode:
		return checkTemplatePipe(n.Pipe, inWith)
	case *parse.IfNode:
		return walkBranch(&n.BranchNode, inWith, inWith)
	case *parse.WithNode:
		return walkBranch(&n.BranchNode, inWith, true)
	default:
		return fmt.Errorf("%s is not supported", node)
	}
	return nil
}

func walkBranch(branch *parse.BranchNode, inWith, bodyInWith bool) error {
	if err := checkTemplatePipe(branch.Pipe, inWith); err != nil {
		return err
	}
	if err := walkTemplateNode(branch.List, bodyInWith); err != nil {
		return err
	}
	return walkTemplateNode(branch.ElseList, inWith)
}

func checkTemplatePipe(pipe *parse.PipeNode, inWith bool) error {
	if pipe == nil {
		return nil
	}
	if len(pipe.Decl) > 0 {
		return errors.New("variables are not supported")
	}
	for _, cmd := range pipe.Cmds {
		for _, arg := range cmd.Args {
			switch a := arg.(type) {
			case *parse.StringNode, *parse.BoolNode, *parse.NumberNode, *parse.DotNode:
			case *parse.FieldNode:
				if err := checkTemplateField(a, inWith); err != nil {
					return err
				}
			case *parse.IdentifierNode:
				if !allowedTemplateFuncs[a.Ident] {
					return fmt.Errorf("function %q is not supported", a.Ident)
				}
			case *parse.PipeNode:
				if err := checkTemplatePipe(a, inWith); err != nil {
					return err
				}
			default:
				return fmt.Errorf("%s is not supported", arg)
			}
		}
	}
	return nil
}

func checkTemplateField(field *parse.FieldNode, inWith bool) error {
	if inWith {
		return fmt.Errorf("%s can't be used inside with, use . instead", field)
	}
	if len(field.Ident) != 1 || !messageDataFields[field.Ident[0]] {
		return fmt.Errorf("field %s does not exist", field)
	}
	return nil
}

type limitedBuilder struct {
	strings.Builder
}

func (b *limitedBuilder) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxRenderedMessageLength {
		return 0, errRenderedMessageTooLong
	}
	return b.Builder.Write(p)
}

func renderMessage(messageTemplate *string, data MessageData) (string, error) {
	if messageTemplate == nil || strings.TrimSpace(*messageTemplate) == "" {
		return data.Message, nil
	}

	rendered, err := RenderMessageTemplate(*messageTemplate, data)
	if err != nil {
		return data.Message, err
	}
	if strings.TrimSpace(rendered) == "" {
		return data.Message, fmt.Errorf("%w: renders an empty message", ErrInvalidMessageTemplate)
	}

	return rendered, nil
}

const MaxDetailLength = 500

func TruncateDetail(detail string) string {
	runes := []rune(detail)
	if len(runes) <= MaxDetailLength {
		return detail
	}
	return string(runes[:MaxDetailLength]) + "…"
}
