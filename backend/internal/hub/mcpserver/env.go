package mcpserver

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationenv"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/seclog"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/envrules"
	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxEnvPreviewsPerUser limits the changes kept in memory, the oldest ones are
// dropped first.
const maxEnvPreviewsPerUser = 10

var errEnvPreviewMismatch = errors.New("the preview is expired or was already used; call preview_env_update again and show the user the changes")

var listEnvTool = &mcp.Tool{
	Name:        "list_env",
	Description: "Lists the env files of an application on its agent with their variables. The values of secrets are never returned, only whether they are set.",
	Annotations: &mcp.ToolAnnotations{Title: "List environment variables", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

var previewEnvUpdateTool = &mcp.Tool{
	Name: "preview_env_update",
	Description: "Checks changes to the environment variables of an application and shows what they would do. Nothing is saved. " +
		"Returns the previewId that update_env needs. Show the changes to the user before applying them, but don't repeat the values of secrets.",
	Annotations: &mcp.ToolAnnotations{Title: "Preview environment update", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

var updateEnvTool = &mcp.Tool{
	Name: "update_env",
	Description: "Writes the changes of a preview_env_update to the env files on the agent and redeploys the application, which recreates the services that use them. " +
		"Only call it once the user agreed to the preview. It is refused when an env file changed since. The previous values of secrets can't be restored.",
	Annotations: &mcp.ToolAnnotations{Title: "Update environment variables", DestructiveHint: new(true), OpenWorldHint: new(false)},
}

type envVariable struct {
	Key      string  `json:"key"`
	IsSecret bool    `json:"isSecret"`
	IsSet    bool    `json:"isSet" jsonschema:"whether it has a value"`
	Value    *string `json:"value,omitempty" jsonschema:"left out for secrets"`
}

type envFile struct {
	Path      string        `json:"path" jsonschema:"path relative to the compose file"`
	Services  []string      `json:"services" jsonschema:"the services that use the file"`
	Variables []envVariable `json:"variables"`
}

type listEnvOutput struct {
	Files []envFile `json:"files"`
}

type envChangeInput struct {
	Key      string  `json:"key"`
	Value    *string `json:"value,omitempty" jsonschema:"the new value, required unless delete is true"`
	Delete   bool    `json:"delete,omitempty" jsonschema:"removes the variable"`
	IsSecret *bool   `json:"isSecret,omitempty" jsonschema:"whether OrcaCD hides the value. Left out, a variable stays what it is and a new one becomes a secret. A secret can't be made visible again."`
}

type envFileInput struct {
	Path    string           `json:"path" jsonschema:"the path of the env file from list_env"`
	Changes []envChangeInput `json:"changes" jsonschema:"the variables to set or delete, all others stay as they are"`
}

type previewEnvUpdateInput struct {
	ApplicationId string         `json:"applicationId" jsonschema:"the id of the application"`
	Files         []envFileInput `json:"files"`
}

type envChangePreview struct {
	Key      string  `json:"key"`
	Change   string  `json:"change" jsonschema:"added, modified, removed or unchanged. A secret that is set again is always modified"`
	IsSecret bool    `json:"isSecret"`
	OldValue *string `json:"oldValue,omitempty" jsonschema:"left out for secrets"`
	NewValue *string `json:"newValue,omitempty" jsonschema:"left out for secrets"`
}

type envFilePreview struct {
	Path     string             `json:"path"`
	Services []string           `json:"services" jsonschema:"the services that use the file"`
	Changes  []envChangePreview `json:"changes"`
}

type previewEnvUpdateOutput struct {
	PreviewId       string           `json:"previewId" jsonschema:"pass to update_env to apply exactly these changes"`
	ExpiresAt       time.Time        `json:"expiresAt"`
	ApplicationName string           `json:"applicationName"`
	Files           []envFilePreview `json:"files"`
}

type updateEnvInput struct {
	ApplicationId string `json:"applicationId" jsonschema:"the id of the application"`
	PreviewId     string `json:"previewId" jsonschema:"the previewId returned by preview_env_update"`
}

// envPreviews keeps the previewed changes, so the client doesn't send the values
// again and can't apply others than the user saw.
var envPreviews = &envPreviewStore{byID: map[string]envPreview{}}

type envPreview struct {
	userID        string
	applicationID string
	// The agent and the name decide which files are changed.
	agentID         string
	applicationName string
	files           []*messages.EnvFileChanges
	expiresAt       time.Time
}

type envPreviewStore struct {
	mu   sync.Mutex
	byID map[string]envPreview
}

func (s *envPreviewStore) add(preview envPreview) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	count, oldest := 0, ""
	for id, stored := range s.byID {
		if now().After(stored.expiresAt) {
			delete(s.byID, id)
			continue
		}
		if stored.userID != preview.userID {
			continue
		}
		count++
		if oldest == "" || stored.expiresAt.Before(s.byID[oldest].expiresAt) {
			oldest = id
		}
	}
	if count >= maxEnvPreviewsPerUser {
		delete(s.byID, oldest)
	}
	id := rand.Text()
	s.byID[id] = preview
	return id
}

// take returns a preview once, if it was made by the user for the application
// as it is now.
func (s *envPreviewStore) take(id, userID string, application *models.Application) (envPreview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	preview, ok := s.byID[id]
	if !ok || preview.userID != userID || preview.applicationID != application.Id {
		return envPreview{}, false
	}
	delete(s.byID, id)
	if now().After(preview.expiresAt) || preview.agentID != application.AgentId || preview.applicationName != application.Name.String() {
		return envPreview{}, false
	}
	return preview, true
}

func (c *caller) listEnv(ctx context.Context, _ *mcp.CallToolRequest, in applicationInput) (*mcp.CallToolResult, listEnvOutput, error) {
	application, err := c.loadApplication(ctx, in.ApplicationId, models.ActionRead)
	if err != nil {
		return nil, listEnvOutput{}, err
	}
	files, err := loadEnv(ctx, application)
	if err != nil {
		return nil, listEnvOutput{}, err
	}

	output := listEnvOutput{Files: make([]envFile, 0, len(files))}
	for _, file := range files {
		variables := make([]envVariable, 0, len(file.Entries))
		for _, entry := range file.Entries {
			variables = append(variables, envVariable{
				Key:      entry.Key,
				IsSecret: entry.IsSecret,
				IsSet:    !entry.IsSecret || entry.IsSet,
				Value:    visibleValue(entry.IsSecret, entry.Value),
			})
		}
		output.Files = append(output.Files, envFile{Path: file.Path, Services: nonNil(file.Services), Variables: variables})
	}
	return nil, output, nil
}

func (c *caller) previewEnvUpdate(ctx context.Context, _ *mcp.CallToolRequest, in previewEnvUpdateInput) (*mcp.CallToolResult, previewEnvUpdateOutput, error) {
	application, err := c.loadEnvUpdateTarget(ctx, in.ApplicationId)
	if err != nil {
		return nil, previewEnvUpdateOutput{}, err
	}
	current, err := loadEnv(ctx, application)
	if err != nil {
		return nil, previewEnvUpdateOutput{}, err
	}

	updates := make([]*messages.EnvFileChanges, 0, len(in.Files))
	previews := make([]envFilePreview, 0, len(in.Files))
	changed := false
	for _, file := range in.Files {
		index := slices.IndexFunc(current, func(f *messages.EnvFile) bool { return f.Path == file.Path })
		if index < 0 {
			return nil, previewEnvUpdateOutput{}, fmt.Errorf("env file %q is not used by the application, list_env returns the ones that are", file.Path)
		}
		update, preview, err := planEnvChanges(current[index], file.Changes)
		if err != nil {
			return nil, previewEnvUpdateOutput{}, fmt.Errorf("env file %q: %w", file.Path, err)
		}
		changed = changed || slices.ContainsFunc(preview.Changes, func(change envChangePreview) bool { return change.Change != "unchanged" })
		updates, previews = append(updates, update), append(previews, preview)
	}
	if err := applicationenv.Validate(updates); err != nil {
		return nil, previewEnvUpdateOutput{}, err
	}
	if !changed {
		return nil, previewEnvUpdateOutput{}, errors.New("nothing to change, the variables already have these values")
	}

	expiresAt := now().Add(previewTTL)
	return nil, previewEnvUpdateOutput{
		PreviewId: envPreviews.add(envPreview{
			userID:          c.user.Id,
			applicationID:   application.Id,
			agentID:         application.AgentId,
			applicationName: application.Name.String(),
			files:           updates,
			expiresAt:       expiresAt,
		}),
		ExpiresAt:       expiresAt.UTC().Truncate(time.Second),
		ApplicationName: application.Name.String(),
		Files:           previews,
	}, nil
}

func (c *caller) updateEnv(ctx context.Context, _ *mcp.CallToolRequest, in updateEnvInput) (*mcp.CallToolResult, operationOutput, error) {
	application, err := c.loadEnvUpdateTarget(ctx, in.ApplicationId)
	if err != nil {
		return nil, operationOutput{}, err
	}
	if err := requireEnvAgent(application); err != nil {
		return nil, operationOutput{}, err
	}
	preview, ok := envPreviews.take(in.PreviewId, c.user.Id, application)
	if !ok {
		return nil, operationOutput{}, errEnvPreviewMismatch
	}

	output, err := c.runOperation(ctx, application.Id, applicationenv.UpdateTimeout, func(ctx context.Context, request *gin.Context) (string, error) {
		result, err := websocket.DefaultHub.UpdateEnv(ctx, application.AgentId, application.Id, application.Name.String(), preview.files)
		if errors.Is(err, context.DeadlineExceeded) {
			return "", errors.New("the agent did not respond in time, the changes may have been saved: check them with list_env")
		}
		if err != nil {
			return "", agentCallError(application.AgentId, err)
		}
		if result.Conflict {
			return "", errors.New("an env file changed since the preview, nothing was saved; call preview_env_update again and show the user the changes")
		}
		// The changes are audited even if only the redeploy failed.
		if result.Success || strings.HasPrefix(result.ErrorMessage, envrules.SavedRedeployFailedPrefix) {
			utils.RecordAuditLog(request, "updated-environment", "application", application.Id, application.Name.String())
		}
		if !result.Success {
			return "", agentFailure(result.ErrorMessage, "the agent failed to update the env files")
		}
		return "environment updated and application redeployed", nil
	})
	return nil, output, err
}

// loadEnvUpdateTarget needs both permissions, as an update redeploys the
// application.
func (c *caller) loadEnvUpdateTarget(ctx context.Context, id string) (*models.Application, error) {
	application, err := c.loadApplication(ctx, id, models.ActionUpdate)
	if err != nil {
		return nil, err
	}
	if !c.perms.Can(models.ResourceApplication, models.ActionDeploy, id) {
		seclog.Warn(c.request, seclog.AccessDenied, "reason", "insufficient_permissions",
			"resource", string(models.ResourceApplication), "action", string(models.ActionDeploy), "resource_id", id)
		return nil, errApplicationNotFound
	}
	return application, nil
}

func requireEnvAgent(application *models.Application) error {
	if websocket.DefaultHub == nil {
		return errInternal
	}
	if _, online := websocket.DefaultHub.GetClient(application.AgentId); !online {
		return errAgentOffline
	}
	return applicationenv.CheckAgent(application.Agent.Version)
}

func loadEnv(ctx context.Context, application *models.Application) ([]*messages.EnvFile, error) {
	if err := requireEnvAgent(application); err != nil {
		return nil, err
	}
	result, err := websocket.DefaultHub.ListEnv(ctx, application.AgentId, application.Id, application.Name.String())
	if err != nil {
		return nil, agentCallError(application.AgentId, err)
	}
	if !result.Success {
		return nil, agentFailure(result.ErrorMessage, "the agent failed to load the env files")
	}

	files := slices.DeleteFunc(result.EnvFiles, func(file *messages.EnvFile) bool { return file == nil })
	for _, file := range files {
		file.Entries = slices.DeleteFunc(file.Entries, func(entry *messages.EnvEntry) bool { return entry == nil })
	}
	return files, nil
}

// planEnvChanges turns the requested changes of a file into the ones for the
// agent and what they do to it.
func planEnvChanges(file *messages.EnvFile, changes []envChangeInput) (*messages.EnvFileChanges, envFilePreview, error) {
	update := &messages.EnvFileChanges{Path: file.Path, ExpectedRevision: file.Revision}
	preview := envFilePreview{Path: file.Path, Services: nonNil(file.Services), Changes: []envChangePreview{}}

	for _, change := range changes {
		var old *messages.EnvEntry
		if index := slices.IndexFunc(file.Entries, func(entry *messages.EnvEntry) bool { return entry.Key == change.Key }); index >= 0 {
			old = file.Entries[index]
		}
		shown := envChangePreview{Key: change.Key, IsSecret: old == nil || old.IsSecret}
		if old != nil {
			shown.OldValue = visibleValue(old.IsSecret, old.Value)
		}

		if change.Delete {
			shown.Change = "removed"
			if old == nil {
				shown.Change = "unchanged"
			}
			update.Changes = append(update.Changes, &messages.EnvChange{Key: change.Key, Delete: true})
			preview.Changes = append(preview.Changes, shown)
			continue
		}

		if change.Value == nil {
			return nil, envFilePreview{}, fmt.Errorf("key %q needs a value or delete", change.Key)
		}
		if change.IsSecret != nil {
			shown.IsSecret = *change.IsSecret
		}
		switch {
		case old == nil:
			shown.Change = "added"
		case old.IsSecret && !shown.IsSecret:
			return nil, envFilePreview{}, fmt.Errorf("key %q is a secret and can't be made visible", change.Key)
		case !shown.IsSecret && old.Value == *change.Value:
			shown.Change = "unchanged"
		default:
			shown.Change = "modified"
		}
		shown.NewValue = visibleValue(shown.IsSecret, *change.Value)
		update.Changes = append(update.Changes, &messages.EnvChange{Key: change.Key, Value: *change.Value, IsSecret: shown.IsSecret})
		preview.Changes = append(preview.Changes, shown)
	}
	return update, preview, nil
}

func visibleValue(isSecret bool, value string) *string {
	if isSecret {
		return nil
	}
	return &value
}
