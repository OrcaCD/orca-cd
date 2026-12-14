package routes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applications"
	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"github.com/OrcaCD/orca-cd/internal/hub/repositories"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/shared/httpclient"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

func setupTestDBWithRepos(t *testing.T) {
	t.Helper()
	setupTestDB(t)
	if err := db.DB.AutoMigrate(&models.Repository{}, &models.Agent{}, &models.Application{}, &models.ApplicationEvent{}, &models.ApplicationDeployment{}); err != nil {
		t.Fatalf("failed to migrate Repository/Agent/Application: %v", err)
	}
}

func makeAuthContext(t *testing.T, userID string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	auth.SetClaims(c, &auth.UserClaims{Subject: userID})
	auth.SetUser(c, &models.User{Id: userID, Name: "Test User", Email: "test@example.com"})
	rbac.Set(c, rbac.Admin())
	return c, w
}

// newAdminRouter returns a router whose requests have all permissions.
func newAdminRouter() *gin.Engine {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		rbac.Set(c, rbac.Admin())
		c.Next()
	})
	return router
}

func TestListRepositoriesHandler_Empty(t *testing.T) {
	setupTestDBWithRepos(t)

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories", nil)

	ListRepositoriesHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body []repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(body) != 0 {
		t.Errorf("expected 0 repositories, got %d", len(body))
	}
}

func TestListRepositoriesHandler_ReturnsAll(t *testing.T) {
	setupTestDBWithRepos(t)

	repos := []models.Repository{
		{
			Name:       "Repo A",
			Url:        "https://github.com/owner/repo-a",
			Provider:   models.GitHub,
			AuthMethod: models.AuthMethodNone,
			SyncType:   models.SyncTypeManual,
			SyncStatus: models.SyncStatusUnknown,
			CreatedBy:  "user-1",
		},
		{
			Name:       "Repo B",
			Url:        "https://github.com/owner/repo-b",
			Provider:   models.GitHub,
			AuthMethod: models.AuthMethodToken,
			SyncType:   models.SyncTypeManual,
			SyncStatus: models.SyncStatusUnknown,
			CreatedBy:  "user-2",
		},
	}
	for i := range repos {
		if err := db.DB.Select("*").Create(&repos[i]).Error; err != nil {
			t.Fatalf("failed to seed repo: %v", err)
		}
	}

	agent := models.Agent{
		Name:   crypto.EncryptedString("Test Agent"),
		KeyId:  crypto.EncryptedString("test-agent-key"),
		Status: models.AgentStatusOffline,
	}
	if err := db.DB.WithContext(t.Context()).Create(&agent).Error; err != nil {
		t.Fatalf("failed to seed agent: %v", err)
	}

	applications := []models.Application{
		{
			Name:          crypto.EncryptedString("App A"),
			RepositoryId:  repos[0].Id,
			AgentId:       agent.Id,
			SyncStatus:    models.UnknownSync,
			HealthStatus:  models.UnknownHealth,
			Branch:        "main",
			Commit:        "abc123",
			CommitMessage: "seed",
			Path:          "/",
			ComposeFile:   crypto.EncryptedString("services: {}"),
		},
		{
			Name:          crypto.EncryptedString("App B"),
			RepositoryId:  repos[0].Id,
			AgentId:       agent.Id,
			SyncStatus:    models.UnknownSync,
			HealthStatus:  models.UnknownHealth,
			Branch:        "main",
			Commit:        "def456",
			CommitMessage: "seed",
			Path:          "/",
			ComposeFile:   crypto.EncryptedString("services: {}"),
		},
		{
			Name:          crypto.EncryptedString("App C"),
			RepositoryId:  repos[1].Id,
			AgentId:       agent.Id,
			SyncStatus:    models.UnknownSync,
			HealthStatus:  models.UnknownHealth,
			Branch:        "main",
			Commit:        "ghi789",
			CommitMessage: "seed",
			Path:          "/",
			ComposeFile:   crypto.EncryptedString("services: {}"),
		},
	}
	for i := range applications {
		if err := db.DB.WithContext(t.Context()).Select("*").Create(&applications[i]).Error; err != nil {
			t.Fatalf("failed to seed application: %v", err)
		}
	}

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories", nil)

	ListRepositoriesHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body []repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(body) != 2 {
		t.Errorf("expected 2 repositories, got %d", len(body))
	}

	byName := map[string]repositoryResponse{}
	for i := range body {
		byName[body[i].Name] = body[i]
	}

	repoA, ok := byName["Repo A"]
	if !ok {
		t.Fatal("expected Repo A in response")
	}
	if repoA.AppCount != 2 {
		t.Fatalf("expected Repo A appCount %d, got %d", 2, repoA.AppCount)
	}

	repoB, ok := byName["Repo B"]
	if !ok {
		t.Fatal("expected Repo B in response")
	}
	if repoB.AppCount != 1 {
		t.Fatalf("expected Repo B appCount %d, got %d", 1, repoB.AppCount)
	}
}

func TestGetRepositoryHandler_NotFound(t *testing.T) {
	setupTestDBWithRepos(t)

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories/nonexistent", nil)
	c.Params = gin.Params{{Key: "id", Value: "nonexistent"}}

	GetRepositoryHandler(c)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGetRepositoryHandler_ReturnsRepository(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "Repo A",
		Url:        "https://github.com/owner/repo-a",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	agent := models.Agent{
		Name:   crypto.EncryptedString("Test Agent"),
		KeyId:  crypto.EncryptedString("test-agent-key"),
		Status: models.AgentStatusOffline,
	}
	if err := db.DB.WithContext(t.Context()).Create(&agent).Error; err != nil {
		t.Fatalf("failed to seed agent: %v", err)
	}

	apps := []models.Application{
		{
			Name:          crypto.EncryptedString("App A"),
			RepositoryId:  repo.Id,
			AgentId:       agent.Id,
			SyncStatus:    models.UnknownSync,
			HealthStatus:  models.UnknownHealth,
			Branch:        "main",
			Commit:        "abc123",
			CommitMessage: "seed",
			Path:          "/",
			ComposeFile:   crypto.EncryptedString("services: {}"),
		},
		{
			Name:          crypto.EncryptedString("App B"),
			RepositoryId:  repo.Id,
			AgentId:       agent.Id,
			SyncStatus:    models.UnknownSync,
			HealthStatus:  models.UnknownHealth,
			Branch:        "main",
			Commit:        "def456",
			CommitMessage: "seed",
			Path:          "/",
			ComposeFile:   crypto.EncryptedString("services: {}"),
		},
	}
	for i := range apps {
		if err := db.DB.WithContext(t.Context()).Select("*").Create(&apps[i]).Error; err != nil {
			t.Fatalf("failed to seed application: %v", err)
		}
	}

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories/"+repo.Id, nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	GetRepositoryHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.Id != repo.Id {
		t.Errorf("expected id %q, got %q", repo.Id, body.Id)
	}
	if body.Name != "Repo A" {
		t.Errorf("expected name %q, got %q", "Repo A", body.Name)
	}
	if body.AppCount != 2 {
		t.Errorf("expected appCount 2, got %d", body.AppCount)
	}
	if body.WebhookSecret != nil {
		t.Errorf("expected no webhookSecret in response, got %q", *body.WebhookSecret)
	}
}

func TestCreateRepositoryHandler_InvalidRequest(t *testing.T) {
	setupTestDBWithRepos(t)

	tests := []struct {
		name string
		body any
	}{
		{"empty body", nil},
		{"missing url", map[string]any{"provider": "github", "authMethod": "none", "syncType": "manual"}},
		{"missing provider", map[string]any{"url": "https://github.com/o/r", "authMethod": "none", "syncType": "manual"}},
		{"missing authMethod", map[string]any{"url": "https://github.com/o/r", "provider": "github", "syncType": "manual"}},
		{"missing syncType", map[string]any{"url": "https://github.com/o/r", "provider": "github", "authMethod": "none"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reqBody []byte
			if tt.body != nil {
				reqBody, _ = json.Marshal(tt.body)
			}

			c, w := makeAuthContext(t, "user-1")
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
			c.Request.Header.Set("Content-Type", "application/json")

			CreateRepositoryHandler(c)

			if w.Code != http.StatusBadRequest {
				t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestCreateRepositoryHandler_InvalidProvider(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"name":       "My Repo",
		"url":        "https://github.com/owner/repo",
		"provider":   "unsupported",
		"authMethod": "none",
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateRepositoryHandler_InvalidSyncType(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"name":       "My Repo",
		"url":        "https://github.com/owner/repo",
		"provider":   "github",
		"authMethod": "none",
		"syncType":   "invalid",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateRepositoryHandler_DefaultPollingInterval(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"name":       "My Repo",
		"url":        "https://github.com/owner/repo",
		"provider":   "github",
		"authMethod": "none",
		"syncType":   "polling",
		// pollingIntervalSeconds is omitted — should default to 60
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var body repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.PollingIntervalSeconds == nil {
		t.Fatal("expected pollingIntervalSeconds to be set")
	}
	if *body.PollingIntervalSeconds != 60 {
		t.Errorf("expected default pollingIntervalSeconds 60, got %d", *body.PollingIntervalSeconds)
	}
}

func TestCreateRepositoryHandler_PollingIntervalBelowMinimum(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"url":                    "https://github.com/owner/repo",
		"provider":               "github",
		"authMethod":             "none",
		"syncType":               "polling",
		"pollingIntervalSeconds": MinPollingIntervalSeconds - 1,
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}

	if !strings.Contains(w.Body.String(), "pollingIntervalSeconds must be at least") {
		t.Fatalf("expected minimum interval validation error, got: %s", w.Body.String())
	}
}

func TestCreateRepositoryHandler_InvalidURL(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"name":       "My Repo",
		"url":        "not-a-valid-github-url",
		"provider":   "github",
		"authMethod": "none",
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateRepositoryHandler_UnsupportedAuthMethod(t *testing.T) {
	setupTestDBWithRepos(t)

	// GitHub only supports none and token; ssh is not supported
	reqBody, _ := json.Marshal(map[string]any{
		"name":       "My Repo",
		"url":        "https://github.com/owner/repo",
		"provider":   "github",
		"authMethod": "ssh",
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateRepositoryHandler_Success_Manual(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"name":       "My Repo",
		"url":        "https://github.com/owner/my-repo",
		"provider":   "github",
		"authMethod": "none",
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-123")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var body repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.Id == "" {
		t.Error("expected non-empty id")
	}
	if body.Name != "owner/my-repo" {
		t.Errorf("expected name %q, got %q", "owner/my-repo", body.Name)
	}
	if body.Url != "https://github.com/owner/my-repo" {
		t.Errorf("unexpected url: %q", body.Url)
	}
	if body.Provider != "github" {
		t.Errorf("expected provider %q, got %q", "github", body.Provider)
	}
	if body.SyncStatus != "unknown" {
		t.Errorf("expected syncStatus %q, got %q", "unknown", body.SyncStatus)
	}
	if body.CreatedBy != "user-123" {
		t.Errorf("expected createdBy %q, got %q", "user-123", body.CreatedBy)
	}
}

func TestCreateRepositoryHandler_Success_AzureDevOps(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://dev.azure.com/OrcaCD/Platform/_git/orca-cd",
		"provider":   "azure_devops",
		"authMethod": "token",
		"authToken":  "azdo_secret",
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-azure")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var body repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.Name != "OrcaCD/Platform/orca-cd" {
		t.Errorf("expected name %q, got %q", "OrcaCD/Platform/orca-cd", body.Name)
	}
	if body.Provider != "azure_devops" {
		t.Errorf("expected provider %q, got %q", "azure_devops", body.Provider)
	}
	if body.AuthMethod != "token" {
		t.Errorf("expected authMethod %q, got %q", "token", body.AuthMethod)
	}
}

func TestCreateRepositoryHandler_Success_Polling(t *testing.T) {
	setupTestDBWithRepos(t)

	interval := int64(300)
	reqBody, _ := json.Marshal(map[string]any{
		"name":                   "Polled Repo",
		"url":                    "https://github.com/owner/polled-repo",
		"provider":               "github",
		"authMethod":             "token",
		"authToken":              "ghp_secret",
		"syncType":               "polling",
		"pollingIntervalSeconds": interval,
	})

	c, w := makeAuthContext(t, "user-456")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var body repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.PollingIntervalSeconds == nil {
		t.Fatal("expected pollingIntervalSeconds to be set")
	}
	if *body.PollingIntervalSeconds != 300 {
		t.Errorf("expected pollingIntervalSeconds 300, got %d", *body.PollingIntervalSeconds)
	}

	// Verify token was encrypted in DB (not plaintext)
	repo, err := gorm.G[models.Repository](db.DB).Where("id = ?", body.Id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to find repo in DB: %v", err)
	}
	if repo.AuthToken == nil {
		t.Fatal("expected authToken to be stored")
	}
	if repo.AuthToken.String() != "ghp_secret" {
		t.Errorf("expected decrypted token %q, got %q", "ghp_secret", repo.AuthToken.String())
	}
}

func TestCreateRepositoryHandler_OIDCDefaultsAndNormalization(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/oidc-repo",
		"provider":   "github",
		"authMethod": "none",
		"syncType":   "manual",
		// githubActionsOIDCAllowRepoSync/AllowImageSync omitted — should default to true
		"githubActionsOIDCAllowedBranches":  []string{" main ", "main", "", "release"},
		"githubActionsOIDCAllowedWorkflows": []string{" deploy.yml ", ""},
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var body repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if !body.GitHubActionsOIDCAllowRepoSync {
		t.Error("expected githubActionsOIDCAllowRepoSync to default to true")
	}
	if !body.GitHubActionsOIDCAllowImageSync {
		t.Error("expected githubActionsOIDCAllowImageSync to default to true")
	}
	if len(body.GitHubActionsOIDCAllowedBranches) != 2 ||
		body.GitHubActionsOIDCAllowedBranches[0] != "main" || body.GitHubActionsOIDCAllowedBranches[1] != "release" {
		t.Errorf("expected trimmed/deduped branches [main release], got %v", body.GitHubActionsOIDCAllowedBranches)
	}
	if len(body.GitHubActionsOIDCAllowedWorkflows) != 1 || body.GitHubActionsOIDCAllowedWorkflows[0] != "deploy.yml" {
		t.Errorf("expected trimmed workflows [deploy.yml], got %v", body.GitHubActionsOIDCAllowedWorkflows)
	}
}

func TestCreateRepositoryHandler_OIDCAllowedWorkflowsAcceptsYaml(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"url":                               "https://github.com/owner/oidc-yaml-repo",
		"provider":                          "github",
		"authMethod":                        "none",
		"syncType":                          "manual",
		"githubActionsOIDCAllowedWorkflows": []string{"deploy.yaml"},
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateRepositoryHandler_OIDCAllowedWorkflowsRejectsInvalidExtension(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"url":                               "https://github.com/owner/oidc-invalid-workflow-repo",
		"provider":                          "github",
		"authMethod":                        "none",
		"syncType":                          "manual",
		"githubActionsOIDCAllowedWorkflows": []string{"deploy.sh"},
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateRepositoryHandler_OIDCAllowedWorkflowsRejectsInvalidExtension(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "owner/workflow-repo",
		Url:        "https://github.com/owner/workflow-repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	reqBody, _ := json.Marshal(map[string]any{
		"githubActionsOIDCAllowedWorkflows": []string{"deploy.txt"},
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateRepositoryHandler_NoDefaultRepoOrImageSyncWhenOIDCDisabled(t *testing.T) {
	setupTestDBWithRepos(t)

	// githubActionsOIDCEnabled omitted (defaults to false) — both action-scope flags
	// disabled is fine since OIDC isn't active.
	reqBody, _ := json.Marshal(map[string]any{
		"url":                             "https://github.com/owner/oidc-disabled",
		"provider":                        "github",
		"authMethod":                      "none",
		"syncType":                        "manual",
		"githubActionsOIDCAllowRepoSync":  false,
		"githubActionsOIDCAllowImageSync": false,
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateRepositoryHandler_OIDCEnabledWithBothActionsDisabled(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"url":                             "https://github.com/owner/oidc-no-actions",
		"provider":                        "github",
		"authMethod":                      "none",
		"syncType":                        "manual",
		"githubActionsOIDCEnabled":        true,
		"githubActionsOIDCAllowRepoSync":  false,
		"githubActionsOIDCAllowImageSync": false,
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateRepositoryHandler_OIDCAllowedListExceedsMaxItems(t *testing.T) {
	setupTestDBWithRepos(t)

	branches := make([]string, maxOIDCListItems+1)
	for i := range branches {
		branches[i] = fmt.Sprintf("branch-%d", i)
	}
	reqBody, _ := json.Marshal(map[string]any{
		"url":                              "https://github.com/owner/too-many-branches",
		"provider":                         "github",
		"authMethod":                       "none",
		"syncType":                         "manual",
		"githubActionsOIDCAllowedBranches": branches,
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateRepositoryHandler_OIDCEnabledWithBothActionsDisabled(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:                            "owner/repo",
		Url:                             "https://github.com/owner/repo",
		Provider:                        models.GitHub,
		AuthMethod:                      models.AuthMethodNone,
		SyncType:                        models.SyncTypeManual,
		SyncStatus:                      models.SyncStatusUnknown,
		GitHubActionsOIDCEnabled:        true,
		GitHubActionsOIDCAllowRepoSync:  true,
		GitHubActionsOIDCAllowImageSync: true,
		CreatedBy:                       "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	reqBody, _ := json.Marshal(map[string]any{
		"githubActionsOIDCAllowRepoSync":  false,
		"githubActionsOIDCAllowImageSync": false,
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateRepositoryHandler_OIDCAllowedBranchesUpdated(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:                            "owner/repo",
		Url:                             "https://github.com/owner/repo",
		Provider:                        models.GitHub,
		AuthMethod:                      models.AuthMethodNone,
		SyncType:                        models.SyncTypeManual,
		SyncStatus:                      models.SyncStatusUnknown,
		GitHubActionsOIDCAllowRepoSync:  true,
		GitHubActionsOIDCAllowImageSync: true,
		CreatedBy:                       "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	reqBody, _ := json.Marshal(map[string]any{
		"githubActionsOIDCAllowedBranches": []string{"main", "main", " release "},
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(body.GitHubActionsOIDCAllowedBranches) != 2 ||
		body.GitHubActionsOIDCAllowedBranches[0] != "main" || body.GitHubActionsOIDCAllowedBranches[1] != "release" {
		t.Errorf("expected deduped/trimmed branches [main release], got %v", body.GitHubActionsOIDCAllowedBranches)
	}
}

func mockHTTPClient(statusCode int) func() {
	return mockHTTPClientWithBody(statusCode, "{}")
}

func mockHTTPClientWithBody(statusCode int, body string) func() {
	original := httpclient.Default
	httpclient.Default = &http.Client{
		Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: statusCode,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     make(http.Header),
			}, nil
		}),
	}
	return func() { httpclient.Default = original }
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestListRepositoryBranchesHandler_NotFound(t *testing.T) {
	setupTestDBWithRepos(t)

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories/nonexistent/branches", nil)
	c.Params = gin.Params{{Key: "id", Value: "nonexistent"}}

	ListRepositoryBranchesHandler(c)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestListRepositoryBranchesHandler_Success(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "owner/repo",
		Url:        "https://github.com/owner/repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	restore := mockHTTPClientWithBody(http.StatusOK, `[{"name":"release"},{"name":"main"}]`)
	t.Cleanup(restore)

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories/"+repo.Id+"/branches", nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	ListRepositoryBranchesHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body []string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	if len(body) != 2 {
		t.Fatalf("expected 2 branches, got %d", len(body))
	}
	if body[0] != "main" || body[1] != "release" {
		t.Fatalf("expected sorted branches [main release], got %v", body)
	}
}

func TestListRepositoryBranchesHandler_UnsupportedProvider(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "owner/repo",
		Url:        "https://bitbucket.org/owner/repo",
		Provider:   models.Bitbucket,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories/"+repo.Id+"/branches", nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	ListRepositoryBranchesHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestListRepositoryTreeHandler_RequiresBranch(t *testing.T) {
	setupTestDBWithRepos(t)

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories/repo-id/tree", nil)
	c.Params = gin.Params{{Key: "id", Value: "repo-id"}}

	ListRepositoryTreeHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestListRepositoryTreeHandler_Success(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "owner/repo",
		Url:        "https://github.com/owner/repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	restore := mockHTTPClientWithBody(http.StatusOK, `{
		"tree": [
			{"path":"services","type":"tree"},
			{"path":"docker-compose.yml","type":"blob"}
		]
	}`)
	t.Cleanup(restore)

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories/"+repo.Id+"/tree?branch=main", nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	ListRepositoryTreeHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body []struct {
		Path string `json:"path"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	if len(body) != 2 {
		t.Fatalf("expected 2 tree entries, got %d", len(body))
	}
}

func TestListRepositoryWorkflowsHandler_NotFound(t *testing.T) {
	setupTestDBWithRepos(t)

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories/nonexistent/workflows", nil)
	c.Params = gin.Params{{Key: "id", Value: "nonexistent"}}

	ListRepositoryWorkflowsHandler(c)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestListRepositoryWorkflowsHandler(t *testing.T) {
	tests := []struct {
		name         string
		provider     models.RepositoryProvider
		url          string
		githubStatus int
		wantStatus   int
		wantBody     string
	}{
		{"success", models.GitHub, "https://github.com/owner/repo", http.StatusOK, http.StatusOK, `["deploy.yml"]`},
		{"provider error", models.GitHub, "https://github.com/owner/repo", http.StatusForbidden, http.StatusUnprocessableEntity, ""},
		{"provider without workflows", models.GitLab, "https://gitlab.com/owner/repo", http.StatusOK, http.StatusBadRequest, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setupTestDBWithRepos(t)

			repo := models.Repository{
				Name:       "owner/repo",
				Url:        tc.url,
				Provider:   tc.provider,
				AuthMethod: models.AuthMethodNone,
				SyncType:   models.SyncTypeManual,
				SyncStatus: models.SyncStatusUnknown,
				CreatedBy:  "user-1",
			}
			if err := db.DB.Select("*").Create(&repo).Error; err != nil {
				t.Fatalf("failed to seed repo: %v", err)
			}

			t.Cleanup(mockHTTPClientWithBody(tc.githubStatus, `[{"name":"deploy.yml","type":"file"}]`))

			c, w := makeAuthContext(t, "user-1")
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/repositories/"+repo.Id+"/workflows", nil)
			c.Params = gin.Params{{Key: "id", Value: repo.Id}}

			ListRepositoryWorkflowsHandler(c)

			if w.Code != tc.wantStatus {
				t.Fatalf("expected %d, got %d: %s", tc.wantStatus, w.Code, w.Body.String())
			}
			if tc.wantBody != "" && strings.TrimSpace(w.Body.String()) != tc.wantBody {
				t.Fatalf("expected body %s, got %s", tc.wantBody, w.Body.String())
			}
		})
	}
}

func TestCreateRepositoryHandler_DuplicateUrlAndSyncType(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/my-repo",
		"provider":   "github",
		"authMethod": "none",
		"syncType":   "manual",
	})

	// First creation should succeed
	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	CreateRepositoryHandler(c)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 on first create, got %d: %s", w.Code, w.Body.String())
	}

	// Second creation with same URL and syncType should conflict
	reqBody, _ = json.Marshal(map[string]any{
		"url":        "https://github.com/owner/my-repo",
		"provider":   "github",
		"authMethod": "token",
		"authToken":  "ghp_token",
		"syncType":   "manual",
	})
	c, w = makeAuthContext(t, "user-2")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	CreateRepositoryHandler(c)
	if w.Code != http.StatusConflict {
		t.Errorf("expected 409 on duplicate url+syncType, got %d: %s", w.Code, w.Body.String())
	}

	// Same URL with a different syncType should succeed
	reqBody, _ = json.Marshal(map[string]any{
		"url":        "https://github.com/owner/my-repo",
		"provider":   "github",
		"authMethod": "none",
		"syncType":   "webhook",
	})
	c, w = makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	CreateRepositoryHandler(c)
	if w.Code != http.StatusCreated {
		t.Errorf("expected 201 for same url with different syncType, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateRepositoryHandler_DuplicateURLWithGitSuffix(t *testing.T) {
	setupTestDBWithRepos(t)

	create := func(url string) int {
		reqBody, _ := json.Marshal(map[string]any{
			"url":        url,
			"provider":   "github",
			"authMethod": "none",
			"syncType":   "manual",
		})
		c, w := makeAuthContext(t, "user-1")
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
		c.Request.Header.Set("Content-Type", "application/json")
		CreateRepositoryHandler(c)
		return w.Code
	}

	if code := create("https://github.com/owner/my-repo"); code != http.StatusCreated {
		t.Fatalf("expected 201 on first create, got %d", code)
	}
	if code := create("https://github.com/owner/my-repo.git"); code != http.StatusConflict {
		t.Errorf("expected 409 for url with .git suffix, got %d", code)
	}

	if code := create("https://github.com/owner/other.git"); code != http.StatusCreated {
		t.Fatalf("expected 201 on create with .git suffix, got %d", code)
	}
	if code := create("https://github.com/owner/other"); code != http.StatusConflict {
		t.Errorf("expected 409 for url without .git suffix, got %d", code)
	}

	stored, err := gorm.G[models.Repository](db.DB).Where("name = ?", "owner/other").First(t.Context())
	if err != nil {
		t.Fatalf("failed to load repository: %v", err)
	}
	if stored.Url != "https://github.com/owner/other" {
		t.Errorf("expected normalized url, got %q", stored.Url)
	}
}

func TestDeleteRepositoryHandler_NotFound(t *testing.T) {
	setupTestDBWithRepos(t)

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/v1/repositories/nonexistent-id", nil)
	c.Params = gin.Params{{Key: "id", Value: "nonexistent-id"}}

	DeleteRepositoryHandler(c)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestDeleteRepositoryHandler_Success(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "To Delete",
		Url:        "https://github.com/owner/to-delete",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/v1/repositories/"+repo.Id, nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	DeleteRepositoryHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify the record is gone
	var count int64
	db.DB.Model(&models.Repository{}).Where("id = ?", repo.Id).Count(&count)
	if count != 0 {
		t.Error("expected repository to be deleted from DB")
	}
	assertAuditTargetName(t, "deleted", "repository", repo.Id, "To Delete")
}

func countRows(t *testing.T, model any, id string) int64 {
	t.Helper()
	var count int64
	if err := db.DB.Model(model).Where("id = ?", id).Count(&count).Error; err != nil {
		t.Fatalf("failed to count rows: %v", err)
	}
	return count
}

func TestDeleteRepositoryHandler_UndeploysApplications(t *testing.T) {
	setupTestDBWithApplications(t)

	repo := seedTestRepository(t, "https://github.com/owner/repo-delete-undeploy")
	agent := seedTestAgent(t, "agent-repo-delete")
	app1 := seedTestApplication(t, repo.Id, agent.Id, "App One")
	app2 := seedTestApplication(t, repo.Id, agent.Id, "App Two")
	received := withDeletingAgent(t, agent.Id, true, "")

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/v1/repositories/"+repo.Id, nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	DeleteRepositoryHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if got := received.Load(); got != 2 {
		t.Errorf("expected agent to receive 2 delete requests, got %d", got)
	}
	if countRows(t, &models.Repository{}, repo.Id) != 0 {
		t.Error("expected repository to be deleted")
	}
	if countRows(t, &models.Application{}, app1.Id) != 0 || countRows(t, &models.Application{}, app2.Id) != 0 {
		t.Error("expected applications to be deleted")
	}
	assertAuditTargetName(t, "deleted", "application", app1.Id, "App One")
	assertAuditTargetName(t, "deleted", "application", app2.Id, "App Two")
	assertAuditTargetName(t, "deleted", "repository", repo.Id, repo.Name)
}

func TestDeleteRepositoryHandler_AgentOffline_KeepsRepositoryAndApps(t *testing.T) {
	setupTestDBWithApplications(t)
	withOfflineHub(t)

	repo := seedTestRepository(t, "https://github.com/owner/repo-delete-offline")
	agent := seedTestAgent(t, "agent-repo-delete-offline")
	app := seedTestApplication(t, repo.Id, agent.Id, "Offline App")

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/v1/repositories/"+repo.Id, nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	DeleteRepositoryHandler(c)

	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
	}
	if countRows(t, &models.Repository{}, repo.Id) != 1 {
		t.Error("expected repository to remain when agent is offline")
	}
	if countRows(t, &models.Application{}, app.Id) != 1 {
		t.Error("expected application to remain when agent is offline")
	}
}

func TestDeleteRepositoryHandler_AgentFailure_KeepsRepositoryAndApps(t *testing.T) {
	setupTestDBWithApplications(t)

	repo := seedTestRepository(t, "https://github.com/owner/repo-delete-fail")
	agent := seedTestAgent(t, "agent-repo-delete-fail")
	app := seedTestApplication(t, repo.Id, agent.Id, "Failing App")
	withDeletingAgent(t, agent.Id, false, "compose down: boom")

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/v1/repositories/"+repo.Id, nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	DeleteRepositoryHandler(c)

	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d: %s", w.Code, w.Body.String())
	}
	if countRows(t, &models.Repository{}, repo.Id) != 1 {
		t.Error("expected repository to remain when agent removal fails")
	}
	if countRows(t, &models.Application{}, app.Id) != 1 {
		t.Error("expected application to remain when agent removal fails")
	}
}

func TestTestConnectionHandler_InvalidRequest(t *testing.T) {
	setupTestDBWithRepos(t)

	tests := []struct {
		name string
		body any
	}{
		{"empty body", nil},
		{"missing url", map[string]any{"provider": "github", "authMethod": "none"}},
		{"missing provider", map[string]any{"url": "https://github.com/o/r", "authMethod": "none"}},
		{"missing authMethod", map[string]any{"url": "https://github.com/o/r", "provider": "github"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reqBody []byte
			if tt.body != nil {
				reqBody, _ = json.Marshal(tt.body)
			}

			c, w := makeAuthContext(t, "user-1")
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories/test-connection", bytes.NewReader(reqBody))
			c.Request.Header.Set("Content-Type", "application/json")

			TestConnectionHandler(c)

			if w.Code != http.StatusBadRequest {
				t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestTestConnectionHandler_InvalidProvider(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/repo",
		"provider":   "unsupported",
		"authMethod": "none",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories/test-connection", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	TestConnectionHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestTestConnectionHandler_InvalidURL(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "not-a-valid-url",
		"provider":   "github",
		"authMethod": "none",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories/test-connection", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	TestConnectionHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestTestConnectionHandler_ConnectionFailed(t *testing.T) {
	setupTestDBWithRepos(t)
	restore := mockHTTPClient(http.StatusNotFound)
	t.Cleanup(restore)

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/repo",
		"provider":   "github",
		"authMethod": "none",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories/test-connection", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	TestConnectionHandler(c)

	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("expected 422, got %d: %s", w.Code, w.Body.String())
	}

	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body["error"] == "" {
		t.Error("expected non-empty error message")
	}
}

func TestUpdateRepositoryHandler_NotFound(t *testing.T) {
	setupTestDBWithRepos(t)

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/repo",
		"authMethod": "none",
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/nonexistent-id", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "nonexistent-id"}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateRepositoryHandler_InvalidRequest(t *testing.T) {
	tests := []struct {
		name string
		body any
	}{
		{"empty body", nil},
		{"no updatable fields", map[string]any{}},
		{"only authUser without authMethod", map[string]any{"authUser": "user"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestDBWithRepos(t)
			repo := models.Repository{
				Name:       "Test Repo",
				Url:        "https://github.com/owner/repo",
				Provider:   models.GitHub,
				AuthMethod: models.AuthMethodNone,
				SyncType:   models.SyncTypeManual,
				SyncStatus: models.SyncStatusUnknown,
				CreatedBy:  "user-1",
			}
			if err := db.DB.Select("*").Create(&repo).Error; err != nil {
				t.Fatalf("failed to seed repo: %v", err)
			}

			var reqBody []byte
			if tt.body != nil {
				reqBody, _ = json.Marshal(tt.body)
			}

			c, w := makeAuthContext(t, "user-1")
			c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Params = gin.Params{{Key: "id", Value: repo.Id}}

			UpdateRepositoryHandler(c)

			if w.Code != http.StatusBadRequest {
				t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestUpdateRepositoryHandler_InvalidSyncType(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "Test Repo",
		Url:        "https://github.com/owner/repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/repo",
		"authMethod": "none",
		"syncType":   "invalid",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateRepositoryHandler_UnsupportedAuthMethod(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "Test Repo",
		Url:        "https://github.com/owner/repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	// GitHub does not support SSH
	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/repo",
		"authMethod": "ssh",
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateRepositoryHandler_InvalidAuthMethodValue(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "Test Repo",
		Url:        "https://github.com/owner/repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	reqBody, _ := json.Marshal(map[string]any{
		"authMethod": "oauth", // not a recognised auth method
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateRepositoryHandler_PollingIntervalBelowMinimum(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "owner/repo",
		Url:        "https://github.com/owner/repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	reqBody, _ := json.Marshal(map[string]any{
		"url":                    "https://github.com/owner/repo",
		"authMethod":             "none",
		"syncType":               "polling",
		"pollingIntervalSeconds": MinPollingIntervalSeconds - 1,
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}

	if !strings.Contains(w.Body.String(), "pollingIntervalSeconds must be at least") {
		t.Fatalf("expected minimum interval validation error, got: %s", w.Body.String())
	}
}

func TestUpdateRepositoryHandler_Success(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "owner/old-repo",
		Url:        "https://github.com/owner/old-repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	interval := int64(120)
	reqBody, _ := json.Marshal(map[string]any{
		"authMethod":             "token",
		"authToken":              "test-token", //nolint:gosec
		"syncType":               "polling",
		"pollingIntervalSeconds": interval,
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.Url != "https://github.com/owner/old-repo" {
		t.Errorf("expected url %q, got %q", "https://github.com/owner/old-repo", body.Url)
	}
	if body.Name != "owner/old-repo" {
		t.Errorf("expected name %q, got %q", "owner/old-repo", body.Name)
	}
	if body.AuthMethod != "token" {
		t.Errorf("expected authMethod %q, got %q", "token", body.AuthMethod)
	}
	if body.SyncType != "polling" {
		t.Errorf("expected syncType %q, got %q", "polling", body.SyncType)
	}
	if body.PollingIntervalSeconds == nil || *body.PollingIntervalSeconds != 120 {
		t.Errorf("expected pollingIntervalSeconds 120, got %v", body.PollingIntervalSeconds)
	}
}

func TestUpdateRepositoryHandler_SwitchToWebhook(t *testing.T) {
	setupTestDBWithRepos(t)

	repo := models.Repository{
		Name:       "owner/repo",
		Url:        "https://github.com/owner/repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/repo",
		"authMethod": "none",
		"syncType":   "webhook",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.SyncType != "webhook" {
		t.Errorf("expected syncType %q, got %q", "webhook", body.SyncType)
	}
	if body.WebhookSecret == nil || *body.WebhookSecret == "" {
		t.Error("expected webhookSecret to be returned when switching to webhook")
	}
}

func TestUpdateRepositoryHandler_SwitchFromWebhook(t *testing.T) {
	setupTestDBWithRepos(t)

	secret := crypto.EncryptedString("existing-secret")
	repo := models.Repository{
		Name:          "owner/repo",
		Url:           "https://github.com/owner/repo",
		Provider:      models.GitHub,
		AuthMethod:    models.AuthMethodNone,
		SyncType:      models.SyncTypeWebhook,
		SyncStatus:    models.SyncStatusUnknown,
		WebhookSecret: &secret,
		CreatedBy:     "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/repo",
		"authMethod": "none",
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body repositoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.SyncType != "manual" {
		t.Errorf("expected syncType %q, got %q", "manual", body.SyncType)
	}
	if body.WebhookSecret != nil {
		t.Error("expected webhookSecret to be nil after switching away from webhook")
	}

	// Confirm webhook secret is cleared in DB
	updated, err := gorm.G[models.Repository](db.DB).Where("id = ?", repo.Id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to fetch repo from DB: %v", err)
	}
	if updated.WebhookSecret != nil {
		t.Error("expected webhookSecret to be cleared in DB")
	}
}

func TestCreateRepositoryHandler_PublishesSSEEvent(t *testing.T) {
	setupTestDBWithRepos(t)
	broker := newTestSSEBroker(t)
	connID, ch := broker.Subscribe()
	defer broker.Unsubscribe(connID)

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/sse-repo",
		"provider":   "github",
		"authMethod": "none",
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	CreateRepositoryHandler(c)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	select {
	case event := <-ch:
		if event.Type != sse.EventTypeUpdate {
			t.Errorf("expected event type %q, got %q", sse.EventTypeUpdate, event.Type)
		}
		if !slices.Equal(event.URLs(), []string{sse.TopicRepositories.URL()}) {
			t.Errorf("expected URLs %v, got %v", []string{sse.TopicRepositories.URL()}, event.URLs())
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE event")
	}
}

func TestUpdateRepositoryHandler_PublishesSSEEvent(t *testing.T) {
	setupTestDBWithRepos(t)
	broker := newTestSSEBroker(t)
	connID, ch := broker.Subscribe()
	defer broker.Unsubscribe(connID)

	repo := models.Repository{
		Name:       "owner/repo",
		Url:        "https://github.com/owner/repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/repo",
		"authMethod": "none",
		"syncType":   "manual",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPut, "/api/v1/repositories/"+repo.Id, bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	UpdateRepositoryHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	select {
	case event := <-ch:
		if event.Type != sse.EventTypeUpdate {
			t.Errorf("expected event type %q, got %q", sse.EventTypeUpdate, event.Type)
		}
		if !slices.Equal(event.URLs(), []string{sse.TopicRepositories.URL()}) {
			t.Errorf("expected URLs %v, got %v", []string{sse.TopicRepositories.URL()}, event.URLs())
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE event")
	}
}

func TestDeleteRepositoryHandler_PublishesSSEEvent(t *testing.T) {
	setupTestDBWithRepos(t)
	broker := newTestSSEBroker(t)
	connID, ch := broker.Subscribe()
	defer broker.Unsubscribe(connID)

	repo := models.Repository{
		Name:       "To Delete SSE",
		Url:        "https://github.com/owner/sse-delete",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodDelete, "/api/v1/repositories/"+repo.Id, nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	DeleteRepositoryHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	select {
	case event := <-ch:
		if event.Type != sse.EventTypeUpdate {
			t.Errorf("expected event type %q, got %q", sse.EventTypeUpdate, event.Type)
		}
		if !slices.Equal(event.URLs(), []string{sse.TopicRepositories.URL()}) {
			t.Errorf("expected URLs %v, got %v", []string{sse.TopicRepositories.URL()}, event.URLs())
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE event")
	}
}

func TestTestConnectionHandler_Success(t *testing.T) {
	setupTestDBWithRepos(t)
	restore := mockHTTPClient(http.StatusOK)
	t.Cleanup(restore)

	reqBody, _ := json.Marshal(map[string]any{
		"url":        "https://github.com/owner/repo",
		"provider":   "github",
		"authMethod": "token",
		"authToken":  "ghp_mytoken",
	})

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories/test-connection", bytes.NewReader(reqBody))
	c.Request.Header.Set("Content-Type", "application/json")

	TestConnectionHandler(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body["message"] != "connection successful" {
		t.Errorf("expected message %q, got %q", "connection successful", body["message"])
	}
}

func TestSyncRepositoryHandler_NotFound(t *testing.T) {
	setupTestDBWithRepos(t)

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories/nonexistent/sync", nil)
	c.Params = gin.Params{{Key: "id", Value: "nonexistent"}}

	SyncRepositoryHandler(c)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestSyncRepositoryHandler_UnsupportedProvider(t *testing.T) {
	setupTestDBWithRepos(t)

	// Insert a repository with an unregistered provider directly into the DB.
	repo := models.Repository{
		Name:       "Bitbucket Repo",
		Url:        "https://bitbucket.org/owner/repo",
		Provider:   models.Bitbucket,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories/"+repo.Id+"/sync", nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	SyncRepositoryHandler(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestSyncRepositoryHandler_Accepted(t *testing.T) {
	setupTestDBWithRepos(t)
	nop := zerolog.Nop()
	poller := applications.NewPoller(&nop)
	applications.DefaultPoller = poller
	t.Cleanup(func() {
		poller.Stop()
		applications.DefaultPoller = nil
	})

	repo := models.Repository{
		Name:       "GitHub Sync Repo",
		Url:        "https://github.com/owner/repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories/"+repo.Id+"/sync", nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}

	SyncRepositoryHandler(c)

	if w.Code != http.StatusAccepted {
		t.Errorf("expected 202, got %d: %s", w.Code, w.Body.String())
	}
}

func TestSyncRepositoryHandler_ConflictRecordsFailedApplicationEvent(t *testing.T) {
	setupTestDBWithRepos(t)

	originalProvider, err := repositories.Get(models.GitHub)
	if err != nil {
		t.Fatalf("failed to get original GitHub provider: %v", err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	repositories.Register(models.GitHub, &mockRepoProvider{
		onGetLatestCommit: func() {
			close(started)
			<-release
		},
		latestCommitResult: repositories.CommitInfo{Hash: "new-sha", Message: "new commit"},
	})
	t.Cleanup(func() { repositories.Register(models.GitHub, originalProvider) })

	nop := zerolog.Nop()
	poller := applications.NewPoller(&nop)
	applications.DefaultPoller = poller
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		poller.Stop()
		applications.DefaultPoller = nil
	})

	repo := models.Repository{
		Name:       "GitHub Sync Conflict Repo",
		Url:        "https://github.com/owner/conflict-repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}
	agent := models.Agent{
		Name:   crypto.EncryptedString("Test Agent"),
		KeyId:  crypto.EncryptedString("test-agent-key"),
		Status: models.AgentStatusOnline,
	}
	if err := db.DB.Select("*").Create(&agent).Error; err != nil {
		t.Fatalf("failed to seed agent: %v", err)
	}
	app := models.Application{
		Name:          crypto.EncryptedString("Test App"),
		RepositoryId:  repo.Id,
		AgentId:       agent.Id,
		SyncStatus:    models.UnknownSync,
		HealthStatus:  models.UnknownHealth,
		Branch:        "main",
		Commit:        "old-sha",
		CommitMessage: "old commit",
		Path:          "compose.yml",
		ComposeFile:   crypto.EncryptedString("services: {}"),
	}
	if err := db.DB.Select("*").Create(&app).Error; err != nil {
		t.Fatalf("failed to seed application: %v", err)
	}

	if accepted := poller.TriggerSync(&repo, applications.SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling}); !accepted {
		t.Fatal("expected first sync to be accepted")
	}
	<-started

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/repositories/"+repo.Id+"/sync", nil)
	c.Params = gin.Params{{Key: "id", Value: repo.Id}}
	SyncRepositoryHandler(c)

	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
	}
	events, err := gorm.G[models.ApplicationEvent](db.DB).
		Where("application_id = ?", app.Id).Find(t.Context())
	if err != nil {
		t.Fatalf("failed to load application events: %v", err)
	}
	if len(events) != 1 || events[0].Status != models.ApplicationEventFailed ||
		events[0].Source != models.ApplicationEventSourceManual {
		t.Fatalf("expected one failed manual sync event, got %+v", events)
	}

	close(release)
	poller.Stop()
}
