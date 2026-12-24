package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/applications"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"github.com/OrcaCD/orca-cd/internal/hub/repositories"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// fakeProvider only implements what the tools use.
type fakeProvider struct {
	repositories.Provider

	branches []string
	tree     []repositories.TreeEntry
	synced   chan string
	err      error
}

func (p *fakeProvider) ListBranches(context.Context, *models.Repository) ([]string, error) {
	return p.branches, p.err
}

func (p *fakeProvider) ListTree(context.Context, *models.Repository, string) ([]repositories.TreeEntry, error) {
	return p.tree, p.err
}

func (p *fakeProvider) GetLatestCommit(_ context.Context, repo *models.Repository, _ string) (repositories.CommitInfo, error) {
	p.synced <- repo.Id
	return repositories.CommitInfo{}, errors.New("no commit")
}

func useProvider(t *testing.T, provider *fakeProvider) {
	t.Helper()
	previous, err := repositories.Get(models.GitHub)
	if err != nil {
		t.Fatalf("failed to get provider: %v", err)
	}
	repositories.Register(models.GitHub, provider)
	t.Cleanup(func() { repositories.Register(models.GitHub, previous) })
}

func TestListRepositories_HidesSecretsAndOthers(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "visible")
	seedApplication(t, "hidden")
	failed := "authentication failed"
	if _, err := gorm.G[models.Repository](db.DB).Where("id = ?", app.RepositoryId).
		Select("auth_token", "last_sync_error", "sync_status").
		Updates(t.Context(), models.Repository{AuthToken: new(crypto.EncryptedString("secret-token")), LastSyncError: &failed, SyncStatus: models.SyncStatusFailed}); err != nil {
		t.Fatalf("failed to change repository: %v", err)
	}

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceRepository, models.ActionRead, app.RepositoryId)}))
	var raw map[string]any
	if errText := callTool(t, session, "list_repositories", map[string]any{}, &raw); errText != "" {
		t.Fatalf("list_repositories failed: %s", errText)
	}
	encoded, err := json.Marshal(raw)
	if err != nil || strings.Contains(string(encoded), "secret-token") {
		t.Errorf("the token must not be returned: %s, %v", encoded, err)
	}
	var out listRepositoriesOutput
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if len(out.Repositories) != 1 || out.Repositories[0].Name != "owner/visible" || out.Repositories[0].SyncStatus != "failed" || out.Repositories[0].LastSyncError != failed {
		t.Errorf("unexpected repositories: %+v", out.Repositories)
	}
}

func TestBrowseRepository(t *testing.T) {
	setupTestDB(t)
	useHub(t)
	app := seedApplication(t, "web")
	provider := &fakeProvider{branches: []string{"main", "dev"}, tree: []repositories.TreeEntry{
		{Path: "README.md", Type: repositories.TreeEntryTypeFile},
		{Path: "apps", Type: repositories.TreeEntryTypeDir},
		{Path: "apps/web/compose.yml", Type: repositories.TreeEntryTypeFile},
		{Path: "apps-old/compose.yml", Type: repositories.TreeEntryTypeFile},
	}}
	for i := range maxRepositoryFiles {
		provider.tree = append(provider.tree, repositories.TreeEntry{Path: fmt.Sprintf("docs/%d.md", i), Type: repositories.TreeEntryTypeFile})
	}
	useProvider(t, provider)
	session := connect(t, testUser(), rbac.Admin())

	var branches listRepositoryBranchesOutput
	if errText := callTool(t, session, "list_repository_branches", map[string]any{"repositoryId": app.RepositoryId}, &branches); errText != "" {
		t.Fatalf("list_repository_branches failed: %s", errText)
	}
	if !slices.Equal(branches.Branches, provider.branches) {
		t.Errorf("branches = %v, want %v", branches.Branches, provider.branches)
	}

	var files listRepositoryFilesOutput
	if errText := callTool(t, session, "list_repository_files", map[string]any{"repositoryId": app.RepositoryId, "branch": "main", "directory": "/apps/"}, &files); errText != "" {
		t.Fatalf("list_repository_files failed: %s", errText)
	}
	if !slices.Equal(files.Files, []string{"apps/web/compose.yml"}) || files.Truncated {
		t.Errorf("unexpected files: %+v", files)
	}
	files = listRepositoryFilesOutput{}
	if errText := callTool(t, session, "list_repository_files", map[string]any{"repositoryId": app.RepositoryId, "branch": "main"}, &files); errText != "" {
		t.Fatalf("list_repository_files failed: %s", errText)
	}
	if len(files.Files) != maxRepositoryFiles || !files.Truncated {
		t.Errorf("got %d files, truncated %v, want %d and true", len(files.Files), files.Truncated, maxRepositoryFiles)
	}

	provider.err = errors.New("bad credentials")
	if errText := callTool(t, session, "list_repository_branches", map[string]any{"repositoryId": app.RepositoryId}, nil); !strings.Contains(errText, "bad credentials") {
		t.Errorf("error = %q, want the one of the provider", errText)
	}
}

func TestSyncRepository(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	provider := &fakeProvider{synced: make(chan string, 10)}
	useProvider(t, provider)
	nop := zerolog.Nop()
	applications.DefaultPoller = applications.NewPoller(&nop)
	t.Cleanup(func() {
		applications.DefaultPoller.Stop()
		applications.DefaultPoller = nil
	})
	args := map[string]any{"repositoryId": app.RepositoryId}
	sync := grant(models.ResourceRepository, models.ActionSync, app.RepositoryId)

	// The sync would deploy an application the user may only read.
	other := seedApplication(t, "other")
	limited := connect(t, testUser(), rbac.New([]models.RolePermission{
		sync, grant(models.ResourceApplication, models.ActionRead, app.Id), grant(models.ResourceApplication, models.ActionDeploy, other.Id),
	}))
	if errText := callTool(t, limited, "sync_repository", args, nil); !strings.Contains(errText, "insufficient permissions") {
		t.Errorf("error = %q, want insufficient permissions", errText)
	}
	if errText := callTool(t, limited, "sync_repository", map[string]any{"repositoryId": other.RepositoryId}, nil); errText != errRepositoryNotFound.Error() {
		t.Errorf("error = %q, want %q", errText, errRepositoryNotFound.Error())
	}
	if len(provider.synced) != 0 {
		t.Fatal("expected no sync without permission")
	}

	session := connect(t, testUser(), rbac.New([]models.RolePermission{sync, grant(models.ResourceApplication, models.ActionDeploy, app.Id)}))
	if errText := callTool(t, session, "sync_repository", args, nil); errText != "" {
		t.Fatalf("sync_repository failed: %s", errText)
	}
	if id := <-provider.synced; id != app.RepositoryId {
		t.Errorf("synced %q, want %q", id, app.RepositoryId)
	}
}
