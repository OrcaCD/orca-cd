package notifications

import (
	"errors"
	"fmt"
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

	rendered, err := RenderMessageTemplate(trimmed, SampleMessageData(resource))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(rendered) == "" {
		return nil, fmt.Errorf("%w: renders an empty message", ErrInvalidMessageTemplate)
	}

	return &trimmed, nil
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

// checkTemplateNodes only lets through text, fields, constants, if/else/with and
// the allowed functions. Everything else, including variables and loops, is
// rejected, so rendering stays cheap.
func checkTemplateNodes(tmpl *template.Template) error {
	if len(tmpl.Templates()) > 1 {
		return errors.New("define and block are not supported")
	}
	if tmpl.Tree == nil {
		return nil
	}
	return walkTemplateNode(tmpl.Root)
}

func walkTemplateNode(node parse.Node) error {
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return nil
		}
		for _, child := range n.Nodes {
			if err := walkTemplateNode(child); err != nil {
				return err
			}
		}
	case *parse.TextNode, *parse.CommentNode:
	case *parse.ActionNode:
		return checkTemplatePipe(n.Pipe)
	case *parse.IfNode:
		return walkBranch(&n.BranchNode)
	case *parse.WithNode:
		return walkBranch(&n.BranchNode)
	default:
		return fmt.Errorf("%s is not supported", node)
	}
	return nil
}

func walkBranch(branch *parse.BranchNode) error {
	if err := checkTemplatePipe(branch.Pipe); err != nil {
		return err
	}
	if err := walkTemplateNode(branch.List); err != nil {
		return err
	}
	return walkTemplateNode(branch.ElseList)
}

func checkTemplatePipe(pipe *parse.PipeNode) error {
	if pipe == nil {
		return nil
	}
	if len(pipe.Decl) > 0 {
		return errors.New("variables are not supported")
	}
	for _, cmd := range pipe.Cmds {
		for _, arg := range cmd.Args {
			switch a := arg.(type) {
			case *parse.FieldNode, *parse.StringNode, *parse.BoolNode, *parse.NumberNode, *parse.DotNode:
			case *parse.IdentifierNode:
				if !allowedTemplateFuncs[a.Ident] {
					return fmt.Errorf("function %q is not supported", a.Ident)
				}
			case *parse.PipeNode:
				if err := checkTemplatePipe(a); err != nil {
					return err
				}
			default:
				return fmt.Errorf("%s is not supported", arg)
			}
		}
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
