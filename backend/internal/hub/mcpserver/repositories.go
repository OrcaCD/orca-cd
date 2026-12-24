package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applications"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/repositories"
	"github.com/OrcaCD/orca-cd/internal/hub/seclog"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
)

// maxRepositoryFiles keeps the files of a large repository from filling the
// context of the AI agent.
const maxRepositoryFiles = 500

var errRepositoryNotFound = errors.New("repository not found")

var listRepositoriesTool = &mcp.Tool{
	Name:        "list_repositories",
	Description: "Lists the Git repositories the token can read, with how they are synced, whether the last sync worked and its error. Their credentials and webhook secrets are never returned.",
	Annotations: &mcp.ToolAnnotations{Title: "List repositories", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

var listRepositoryBranchesTool = &mcp.Tool{
	Name:        "list_repository_branches",
	Description: "Lists the branches of a repository from its Git provider.",
	Annotations: &mcp.ToolAnnotations{Title: "List repository branches", ReadOnlyHint: true, OpenWorldHint: new(true)},
}

var listRepositoryFilesTool = &mcp.Tool{
	Name:        "list_repository_files",
	Description: "Lists the paths of the files on a branch of a repository from its Git provider, for example to find its compose files. It doesn't return their contents.",
	Annotations: &mcp.ToolAnnotations{Title: "List repository files", ReadOnlyHint: true, OpenWorldHint: new(true)},
}

var syncRepositoryTool = &mcp.Tool{
	Name: "sync_repository",
	Description: "Looks for new commits of a repository now and deploys every application whose files changed, without a preview. " +
		"Only call it once the user agreed. It runs in the background, check its result with list_repositories and list_application_events.",
	Annotations: &mcp.ToolAnnotations{Title: "Sync repository", DestructiveHint: new(true), OpenWorldHint: new(true)},
}

type repositorySummary struct {
	Id             string     `json:"id"`
	Name           string     `json:"name"`
	Url            string     `json:"url"`
	Provider       string     `json:"provider"`
	SyncType       string     `json:"syncType" jsonschema:"polling, webhook or manual"`
	SyncStatus     string     `json:"syncStatus" jsonschema:"unknown, syncing, failed or success"`
	LastSyncError  string     `json:"lastSyncError,omitempty"`
	LastSyncedAt   *time.Time `json:"lastSyncedAt,omitempty"`
	PollingSeconds int64      `json:"pollingIntervalSeconds,omitempty"`
}

type listRepositoriesOutput struct {
	Repositories []repositorySummary `json:"repositories"`
}

type repositoryInput struct {
	RepositoryId string `json:"repositoryId" jsonschema:"the id of the repository"`
}

type listRepositoryBranchesOutput struct {
	Branches []string `json:"branches"`
}

type listRepositoryFilesInput struct {
	RepositoryId string `json:"repositoryId" jsonschema:"the id of the repository"`
	Branch       string `json:"branch"`
	Directory    string `json:"directory,omitempty" jsonschema:"only list the files below this directory"`
}

type listRepositoryFilesOutput struct {
	Files     []string `json:"files"`
	Truncated bool     `json:"truncated,omitempty" jsonschema:"there are more files, use directory to see them"`
}

func (c *caller) listRepositories(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, listRepositoriesOutput, error) {
	repos, err := gorm.G[models.Repository](db.DB).
		Scopes(c.perms.Scope(models.ResourceRepository, models.ActionRead, "id")).
		Omit("auth_user", "auth_token", "webhook_secret").
		Order("created_at ASC").
		Find(ctx)
	if err != nil {
		Log.Error().Err(err).Msg("failed to list repositories")
		return nil, listRepositoriesOutput{}, errInternal
	}

	output := listRepositoriesOutput{Repositories: make([]repositorySummary, 0, len(repos))}
	for i := range repos {
		repo := &repos[i]
		summary := repositorySummary{
			Id:            repo.Id,
			Name:          repo.Name,
			Url:           repo.Url,
			Provider:      string(repo.Provider),
			SyncType:      string(repo.SyncType),
			SyncStatus:    string(repo.SyncStatus),
			LastSyncError: deref(repo.LastSyncError),
			LastSyncedAt:  repo.LastSyncedAt,
		}
		if repo.SyncType == models.SyncTypePolling && repo.PollingInterval != nil {
			summary.PollingSeconds = int64(repo.PollingInterval.Seconds())
		}
		output.Repositories = append(output.Repositories, summary)
	}
	return nil, output, nil
}

func (c *caller) listRepositoryBranches(ctx context.Context, _ *mcp.CallToolRequest, in repositoryInput) (*mcp.CallToolResult, listRepositoryBranchesOutput, error) {
	repo, provider, err := c.loadRepository(ctx, in.RepositoryId, models.ActionRead)
	if err != nil {
		return nil, listRepositoryBranchesOutput{}, err
	}
	branches, err := provider.ListBranches(ctx, repo)
	if err != nil {
		return nil, listRepositoryBranchesOutput{}, fmt.Errorf("the Git provider failed: %w", err)
	}
	return nil, listRepositoryBranchesOutput{Branches: nonNil(branches)}, nil
}

func (c *caller) listRepositoryFiles(ctx context.Context, _ *mcp.CallToolRequest, in listRepositoryFilesInput) (*mcp.CallToolResult, listRepositoryFilesOutput, error) {
	branch := strings.TrimSpace(in.Branch)
	if branch == "" {
		return nil, listRepositoryFilesOutput{}, errors.New("branch is required")
	}
	repo, provider, err := c.loadRepository(ctx, in.RepositoryId, models.ActionRead)
	if err != nil {
		return nil, listRepositoryFilesOutput{}, err
	}
	entries, err := provider.ListTree(ctx, repo, branch)
	if err != nil {
		return nil, listRepositoryFilesOutput{}, fmt.Errorf("the Git provider failed: %w", err)
	}

	prefix := strings.Trim(in.Directory, "/")
	if prefix != "" {
		prefix += "/"
	}
	output := listRepositoryFilesOutput{Files: []string{}}
	for _, entry := range entries {
		if entry.Type != repositories.TreeEntryTypeFile || !strings.HasPrefix(entry.Path, prefix) {
			continue
		}
		if len(output.Files) == maxRepositoryFiles {
			output.Truncated = true
			break
		}
		output.Files = append(output.Files, entry.Path)
	}
	return nil, output, nil
}

func (c *caller) syncRepository(ctx context.Context, _ *mcp.CallToolRequest, in repositoryInput) (*mcp.CallToolResult, startedOutput, error) {
	repo, _, err := c.loadRepository(ctx, in.RepositoryId, models.ActionSync)
	if err != nil {
		return nil, startedOutput{}, err
	}
	// A sync deploys every application of the repository that changed.
	apps, err := gorm.G[models.Application](db.DB).Select("id").Where("repository_id = ?", repo.Id).Find(ctx)
	if err != nil {
		Log.Error().Err(err).Str("repositoryId", repo.Id).Msg("failed to list the applications of a repository")
		return nil, startedOutput{}, errInternal
	}
	for i := range apps {
		if !c.perms.Can(models.ResourceApplication, models.ActionDeploy, apps[i].Id) {
			return nil, startedOutput{}, errors.New("insufficient permissions to deploy the applications of the repository")
		}
	}

	if applications.DefaultPoller == nil {
		return nil, startedOutput{}, errInternal
	}
	if !applications.DefaultPoller.TriggerSync(repo, c.origin()) {
		return nil, startedOutput{}, errors.New("the repository is already being synced")
	}
	return nil, startedOutput{Message: "sync started"}, nil
}

// loadRepository loads a repository and its provider. One the caller may not
// use is reported as not found, like in loadApplication.
func (c *caller) loadRepository(ctx context.Context, id string, action models.PermissionAction) (*models.Repository, repositories.Provider, error) {
	if uuid.Validate(id) != nil {
		return nil, nil, errRepositoryNotFound
	}
	if !c.perms.Can(models.ResourceRepository, action, id) {
		seclog.Warn(c.request, seclog.AccessDenied, "reason", "insufficient_permissions",
			"resource", string(models.ResourceRepository), "action", string(action), "resource_id", id)
		return nil, nil, errRepositoryNotFound
	}
	repo, err := gorm.G[models.Repository](db.DB).Where("id = ?", id).First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, errRepositoryNotFound
		}
		Log.Error().Err(err).Str("repositoryId", id).Msg("failed to load repository")
		return nil, nil, errInternal
	}
	provider, err := repositories.Get(repo.Provider)
	if err != nil {
		return nil, nil, errors.New("unsupported Git provider")
	}
	return &repo, provider, nil
}
