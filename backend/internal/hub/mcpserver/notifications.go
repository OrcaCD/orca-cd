package mcpserver

import (
	"context"
	"errors"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications"
	"github.com/OrcaCD/orca-cd/internal/hub/seclog"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
)

var errNotificationNotFound = errors.New("notification not found")

// sendTestNotification is replaced in tests.
var sendTestNotification = notifications.SendTestNotification

const templateSyntax = "Templates are Go text/template with these fields: .Message (the default text), .Event (like application.deployment.failed), .Application, .Agent, .Repository, .Commit, .Error and .URL. " +
	"Fields that don't fit the event are empty, like .Error of a success. " +
	"Only if, else, with and the functions eq, ne, and, or and not are supported, no loops, variables or other functions. Inside with only . can be used. " +
	"A template has at most 2000 characters."

var listNotificationsTool = &mcp.Tool{
	Name:        "list_notifications",
	Description: "Lists the notifications the token can read with their provider, events and message templates. Their webhook URLs and credentials are never returned.",
	Annotations: &mcp.ToolAnnotations{Title: "List notifications", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

var previewNotificationTemplateTool = &mcp.Tool{
	Name:        "preview_notification_template",
	Description: "Renders a message template with sample data for every event of a resource type. Nothing is saved or sent. " + templateSyntax,
	Annotations: &mcp.ToolAnnotations{Title: "Preview notification template", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

var testNotificationTool = &mcp.Tool{
	Name: "test_notification",
	Description: "Sends a real message with sample data to the channel of a notification, for example to see how the provider formats a template. " +
		"Ask the user first, as others can see the message.",
	Annotations: &mcp.ToolAnnotations{Title: "Send test notification", DestructiveHint: new(false), OpenWorldHint: new(true)},
}

var updateNotificationTemplatesTool = &mcp.Tool{
	Name: "update_notification_templates",
	Description: "Saves the message templates of a notification. Show the user the result of preview_notification_template first and only save it once they agreed. " +
		"It returns the previous templates, so they can be restored.",
	Annotations: &mcp.ToolAnnotations{Title: "Update notification templates", DestructiveHint: new(true), IdempotentHint: true, OpenWorldHint: new(false)},
}

type notificationTemplates struct {
	Applications string `json:"applications" jsonschema:"for application events, empty for the default text"`
	Agents       string `json:"agents" jsonschema:"for agent events, empty for the default text"`
	Repositories string `json:"repositories" jsonschema:"for repository events, empty for the default text"`
}

type notificationSummary struct {
	Id              string                `json:"id"`
	Name            string                `json:"name"`
	Type            string                `json:"type" jsonschema:"the provider, like discord or webhook"`
	Enabled         bool                  `json:"enabled"`
	Status          string                `json:"status" jsonschema:"whether the last message was delivered: unknown, success or error"`
	Events          []string              `json:"events"`
	AllApplications bool                  `json:"allApplications"`
	AllAgents       bool                  `json:"allAgents"`
	AllRepositories bool                  `json:"allRepositories"`
	Templates       notificationTemplates `json:"templates"`
}

type listNotificationsOutput struct {
	Notifications []notificationSummary `json:"notifications"`
}

type previewNotificationTemplateInput struct {
	Resource string `json:"resource" jsonschema:"applications, agents or repositories"`
	Template string `json:"template"`
}

type notificationPreview struct {
	Event       string `json:"event"`
	Message     string `json:"message"`
	DefaultText bool   `json:"defaultText,omitempty" jsonschema:"the template renders nothing for the event, which then gets the default text"`
}

type previewNotificationTemplateOutput struct {
	Previews []notificationPreview `json:"previews"`
}

type testNotificationInput struct {
	NotificationId string  `json:"notificationId" jsonschema:"the id of the notification"`
	Resource       string  `json:"resource" jsonschema:"applications, agents or repositories"`
	Template       *string `json:"template,omitempty" jsonschema:"the template to try, the saved one when left out"`
}

type testNotificationOutput struct {
	Message string `json:"message"`
}

type updateNotificationTemplatesInput struct {
	NotificationId string  `json:"notificationId" jsonschema:"the id of the notification"`
	Applications   *string `json:"applications,omitempty" jsonschema:"for application events, leave it out to keep the template, an empty string resets it to the default text"`
	Agents         *string `json:"agents,omitempty" jsonschema:"for agent events, like applications"`
	Repositories   *string `json:"repositories,omitempty" jsonschema:"for repository events, like applications"`
}

type updateNotificationTemplatesOutput struct {
	Previous notificationTemplates `json:"previous"`
	Current  notificationTemplates `json:"current"`
}

func (c *caller) listNotifications(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, listNotificationsOutput, error) {
	items, err := gorm.G[models.Notification](db.DB).
		Scopes(c.perms.Scope(models.ResourceNotification, models.ActionRead, "id")).
		Omit("config").
		Order("created_at ASC").
		Find(ctx)
	if err != nil {
		Log.Error().Err(err).Msg("failed to list notifications")
		return nil, listNotificationsOutput{}, errInternal
	}

	output := listNotificationsOutput{Notifications: make([]notificationSummary, 0, len(items))}
	for i := range items {
		item := &items[i]
		events := make([]string, 0, len(item.Events))
		for _, event := range item.Events {
			events = append(events, string(event))
		}
		output.Notifications = append(output.Notifications, notificationSummary{
			Id:              item.Id,
			Name:            item.Name.String(),
			Type:            string(item.Type),
			Enabled:         item.Enabled,
			Status:          string(item.Status),
			Events:          events,
			AllApplications: item.AllApplications,
			AllAgents:       item.AllAgents,
			AllRepositories: item.AllRepositories,
			Templates:       toNotificationTemplates(item),
		})
	}
	return nil, output, nil
}

func (c *caller) previewNotificationTemplate(_ context.Context, _ *mcp.CallToolRequest, in previewNotificationTemplateInput) (*mcp.CallToolResult, previewNotificationTemplateOutput, error) {
	resource, err := templateResource(in.Resource)
	if err != nil {
		return nil, previewNotificationTemplateOutput{}, err
	}
	previews, err := notifications.PreviewMessageTemplate(in.Template, resource)
	if err != nil {
		return nil, previewNotificationTemplateOutput{}, err
	}
	output := previewNotificationTemplateOutput{Previews: make([]notificationPreview, 0, len(previews))}
	for _, preview := range previews {
		output.Previews = append(output.Previews, notificationPreview{
			Event: string(preview.Event), Message: preview.Message, DefaultText: preview.Default,
		})
	}
	return nil, output, nil
}

func (c *caller) testNotification(ctx context.Context, _ *mcp.CallToolRequest, in testNotificationInput) (*mcp.CallToolResult, testNotificationOutput, error) {
	resource, err := templateResource(in.Resource)
	if err != nil {
		return nil, testNotificationOutput{}, err
	}
	notification, err := c.loadNotification(ctx, in.NotificationId)
	if err != nil {
		return nil, testNotificationOutput{}, err
	}
	message, err := notifications.TestMessage(notification, resource, in.Template)
	if err != nil {
		return nil, testNotificationOutput{}, err
	}

	sendErr := sendTestNotification(notification.Type, notification.Config.String(), message)
	status := models.NotificationStatusSuccess
	if sendErr != nil {
		Log.Warn().Err(sendErr).Str("notificationId", notification.Id).Msg("test notification failed")
		status = models.NotificationStatusError
	}
	if _, err := gorm.G[models.Notification](db.DB).Where("id = ?", notification.Id).Update(ctx, "status", status); err != nil {
		Log.Error().Err(err).Str("notificationId", notification.Id).Msg("failed to update notification status")
	}
	sse.PublishUpdate(sse.TopicNotifications.For(notification.Id))

	if sendErr != nil {
		// Both are already stripped of the credentials in the config.
		if errors.Is(sendErr, notifications.ErrInvalidNotificationConfig) || errors.Is(sendErr, notifications.ErrNotificationDispatch) {
			return nil, testNotificationOutput{}, sendErr
		}
		return nil, testNotificationOutput{}, errInternal
	}
	return nil, testNotificationOutput{Message: "test notification sent"}, nil
}

func (c *caller) updateNotificationTemplates(ctx context.Context, _ *mcp.CallToolRequest, in updateNotificationTemplatesInput) (*mcp.CallToolResult, updateNotificationTemplatesOutput, error) {
	notification, err := c.loadNotification(ctx, in.NotificationId)
	if err != nil {
		return nil, updateNotificationTemplatesOutput{}, err
	}
	if _, ok := notifications.TargetsOf(notification).ReadableBy(c.perms); !ok {
		return nil, updateNotificationTemplatesOutput{}, errors.New("insufficient permissions: the notification is about resources you cannot access")
	}

	previous := toNotificationTemplates(notification)
	columns, err := notifications.ApplyMessageTemplates(notification, notifications.MessageTemplates{
		Applications: in.Applications, Agents: in.Agents, Repositories: in.Repositories,
	})
	if err != nil {
		return nil, updateNotificationTemplatesOutput{}, err
	}
	if len(columns) == 0 {
		return nil, updateNotificationTemplatesOutput{}, errors.New("no template to change was given")
	}

	rowsAffected, err := gorm.G[models.Notification](db.DB).
		Where("id = ?", notification.Id).
		Select(columns[0].(string), columns[1:]...).
		Updates(ctx, models.Notification{
			ApplicationMessageTemplate: notification.ApplicationMessageTemplate,
			AgentMessageTemplate:       notification.AgentMessageTemplate,
			RepositoryMessageTemplate:  notification.RepositoryMessageTemplate,
		})
	if err != nil {
		Log.Error().Err(err).Str("notificationId", notification.Id).Msg("failed to update notification templates")
		return nil, updateNotificationTemplatesOutput{}, errInternal
	}
	if rowsAffected == 0 {
		return nil, updateNotificationTemplatesOutput{}, errNotificationNotFound
	}

	sse.PublishUpdate(sse.TopicNotifications.For(notification.Id))
	return nil, updateNotificationTemplatesOutput{Previous: previous, Current: toNotificationTemplates(notification)}, nil
}

// loadNotification loads a notification the caller may change. Others are
// reported as not found, like in loadApplication.
func (c *caller) loadNotification(ctx context.Context, id string) (*models.Notification, error) {
	if uuid.Validate(id) != nil {
		return nil, errNotificationNotFound
	}
	if !c.perms.Can(models.ResourceNotification, models.ActionUpdate, id) {
		seclog.Warn(c.request, seclog.AccessDenied, "reason", "insufficient_permissions",
			"resource", string(models.ResourceNotification), "action", string(models.ActionUpdate), "resource_id", id)
		return nil, errNotificationNotFound
	}

	onlyID := func(q gorm.PreloadBuilder) error {
		q.Select("id")
		return nil
	}
	notification, err := gorm.G[models.Notification](db.DB).
		Preload("Applications", onlyID).
		Preload("Agents", onlyID).
		Preload("Repositories", onlyID).
		Where("id = ?", id).
		First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errNotificationNotFound
		}
		Log.Error().Err(err).Str("notificationId", id).Msg("failed to load notification")
		return nil, errInternal
	}
	return &notification, nil
}

func templateResource(value string) (notifications.Resource, error) {
	resource := notifications.Resource(value)
	if !resource.IsValid() {
		return "", errors.New("invalid resource: must be applications, agents or repositories")
	}
	return resource, nil
}

func toNotificationTemplates(notification *models.Notification) notificationTemplates {
	text := func(template *crypto.EncryptedString) string {
		if template == nil {
			return ""
		}
		return template.String()
	}
	return notificationTemplates{
		Applications: text(notification.ApplicationMessageTemplate),
		Agents:       text(notification.AgentMessageTemplate),
		Repositories: text(notification.RepositoryMessageTemplate),
	}
}
