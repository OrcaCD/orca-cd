package routes

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func ptr(s string) *string {
	return new(s)
}

func setupRoutesTestDB(t *testing.T) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "test_routes.db")

	testDB, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: gormlogger.New(
			log.New(os.Stderr, "\n", log.LstdFlags),
			gormlogger.Config{LogLevel: gormlogger.Warn},
		),
	})
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}

	if err := crypto.Init("test-secret-that-is-long-enough-32chars"); err != nil {
		t.Fatalf("failed to init crypto: %v", err)
	}

	if err := testDB.AutoMigrate(
		&models.AuditLog{},
		&models.User{},
		&models.Agent{},
		&models.Repository{},
		&models.Application{},
		&models.OIDCProvider{},
		&models.Role{},
		&models.APIToken{},
		&models.Passkey{},
	); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}

	db.DB = testDB

	t.Cleanup(func() {
		sqlDB, _ := testDB.DB()
		if sqlDB != nil {
			_ = sqlDB.Close()
		}
		db.DB = nil
	})
}

func TestAdminListAuditLogsHandler_ReturnsLogsCorrectly(t *testing.T) {
	setupRoutesTestDB(t)

	gin.SetMode(gin.TestMode)

	mockLog := models.AuditLog{
		Id:         "log-123",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
		EventType:  "user.login",
		UserId:     ptr("user-456"),
		TargetType: "system",
		TargetId:   ptr("target-789"),
		APITokenId: ptr("token-1"),
	}

	if err := db.DB.Create(&mockLog).Error; err != nil {
		t.Fatalf("failed to create mock audit log: %v", err)
	}

	router := gin.New()
	router.GET("/api/v1/admin/audit-logs", AdminListAuditLogsHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var response struct {
		Items   []map[string]any `json:"items"`
		HasMore bool             `json:"hasMore"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}

	if len(response.Items) != 1 {
		t.Fatalf("expected 1 audit log, got %d", len(response.Items))
	}

	auditLogItem := response.Items[0]

	if auditLogItem["id"] != "log-123" {
		t.Errorf("expected id=log-123, got %v", auditLogItem["id"])
	}
	if auditLogItem["eventType"] != "user.login" {
		t.Errorf("expected eventType=user.login, got %v", auditLogItem["eventType"])
	}
	if auditLogItem["targetType"] != "system" {
		t.Errorf("expected targetType=system, got %v", auditLogItem["targetType"])
	}
	if auditLogItem["targetId"] != "target-789" {
		t.Errorf("expected targetId=target-789, got %v", auditLogItem["targetId"])
	}
	if auditLogItem["apiTokenId"] != "token-1" {
		t.Errorf("expected apiTokenId=token-1, got %v", auditLogItem["apiTokenId"])
	}

	timeStr, ok := auditLogItem["createdAt"].(string)
	if !ok {
		t.Fatalf("expected createdAt to be a string, got %T", auditLogItem["createdAt"])
	}

	if _, err := time.Parse(time.RFC3339, timeStr); err != nil {
		t.Fatalf("expected time to be in RFC3339 format, got %s (error: %v)", timeStr, err)
	}
}

func TestAdminListAuditLogsHandler_LimitAndHasMore(t *testing.T) {
	setupRoutesTestDB(t)
	gin.SetMode(gin.TestMode)

	for i := range 2 {
		mockLog := models.AuditLog{
			Id:         fmt.Sprintf("log-%d", i),
			CreatedAt:  time.Now(),
			UpdatedAt:  time.Now(),
			EventType:  "user.login",
			TargetType: "system",
		}

		if err := db.DB.Create(&mockLog).Error; err != nil {
			t.Fatalf("failed to create log: %v", err)
		}
	}

	router := gin.New()
	router.GET("/api/v1/admin/audit-logs", AdminListAuditLogsHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs?limit=1", nil)

	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var response struct {
		Items   []map[string]any `json:"items"`
		HasMore bool             `json:"hasMore"`
	}

	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("invalid json: %v", err)
	}

	if len(response.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(response.Items))
	}

	if response.HasMore != true {
		t.Fatalf("expected hasMore=true")
	}
}

func TestAdminListAuditLogsHandler_Offset(t *testing.T) {
	setupRoutesTestDB(t)
	gin.SetMode(gin.TestMode)

	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	for i := range 3 {
		mockLog := models.AuditLog{
			Id:         fmt.Sprintf("log-offset-%d", i),
			CreatedAt:  base.Add(time.Duration(i) * time.Minute),
			EventType:  "user.login",
			TargetType: "system",
		}
		if err := db.DB.Create(&mockLog).Error; err != nil {
			t.Fatalf("failed to create log: %v", err)
		}
	}

	router := gin.New()
	router.GET("/api/v1/admin/audit-logs", AdminListAuditLogsHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs?limit=1&offset=1", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d. Body: %s", w.Code, w.Body.String())
	}

	var response struct {
		Items   []map[string]any `json:"items"`
		HasMore bool             `json:"hasMore"`
	}

	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("invalid json: %v", err)
	}

	if len(response.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(response.Items))
	}

	// results are DESC, so offset=1 skips the newest, returning the middle one
	if response.Items[0]["id"] != "log-offset-1" {
		t.Fatalf("expected log-offset-1, got %v", response.Items[0]["id"])
	}

	if !response.HasMore {
		t.Fatalf("expected hasMore=true")
	}
}

func TestAdminListAuditLogsHandler_InvalidLimit(t *testing.T) {
	setupRoutesTestDB(t)
	gin.SetMode(gin.TestMode)

	mockLog := models.AuditLog{
		Id:         "log-1",
		EventType:  "user.login",
		TargetType: "system",
	}

	if err := db.DB.Create(&mockLog).Error; err != nil {
		t.Fatalf("failed to create log: %v", err)
	}

	router := gin.New()
	router.GET("/api/v1/admin/audit-logs", AdminListAuditLogsHandler)

	for _, query := range []string{"limit=abc", "limit=0", "limit=-1", "limit=-5", "offset=-1"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs?"+query, nil)

		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", query, w.Code)
		}
	}
}

func TestAdminListAuditLogsHandler_Search(t *testing.T) {
	setupRoutesTestDB(t)
	gin.SetMode(gin.TestMode)

	user := models.User{Id: "user-search", Name: "Jane Admin", Email: "jane@example.com"}
	if err := db.DB.Create(&user).Error; err != nil {
		t.Fatalf("failed to create user: %v", err)
	}

	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	logs := []models.AuditLog{
		{Id: "log-user", CreatedAt: base, UserId: &user.Id, EventType: "created", TargetType: "application", TargetId: ptr("app-123")},
		{Id: "log-token", CreatedAt: base.Add(time.Minute), EventType: "rotated-token", TargetType: "agent", TargetId: ptr("agent-456")},
		{Id: "log-oidc", CreatedAt: base.Add(2 * time.Minute), EventType: "deleted", TargetType: "oidc-provider"},
	}
	for i := range logs {
		if err := db.DB.Create(&logs[i]).Error; err != nil {
			t.Fatalf("failed to create log: %v", err)
		}
	}

	router := gin.New()
	router.GET("/api/v1/admin/audit-logs", AdminListAuditLogsHandler)

	tests := []struct {
		search string
		want   []string
	}{
		{search: "jane admin", want: []string{"log-user"}},
		{search: "EXAMPLE.COM", want: []string{"log-user"}},
		{search: "app-123", want: []string{"log-user"}},
		{search: "rotated-token", want: []string{"log-token"}},
		{search: "oidc-provider", want: []string{"log-oidc"}},
		{search: "", want: []string{"log-oidc", "log-token", "log-user"}},
	}
	for _, tt := range tests {
		t.Run(tt.search, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs?search="+url.QueryEscape(tt.search), nil)
			router.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d. Body: %s", w.Code, w.Body.String())
			}

			var response struct {
				Items []auditLogResponse `json:"items"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatalf("invalid json: %v", err)
			}

			got := make([]string, 0, len(response.Items))
			for _, item := range response.Items {
				got = append(got, item.Id)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("ids=%v, want %v", got, tt.want)
			}
		})
	}
}

func TestAdminListAuditLogsHandler_ResolvesTargetsAndSearchByName(t *testing.T) {
	setupRoutesTestDB(t)
	gin.SetMode(gin.TestMode)

	user := models.User{Id: "user-1", Name: "Alice Admin", Email: "alice@example.com"}
	if err := db.DB.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	agent := models.Agent{Id: "agent-1", Name: crypto.EncryptedString("Prod Node"), Icon: "cloud", KeyId: crypto.EncryptedString("key-1")}
	if err := db.DB.Create(&agent).Error; err != nil {
		t.Fatalf("create agent: %v", err)
	}
	repo := models.Repository{Id: "repo-1", Name: "infra-compose", Url: "https://github.com/org/infra", Provider: models.GitHub, AuthMethod: models.AuthMethodNone, SyncType: models.SyncTypeManual, SyncStatus: models.SyncStatusSuccess, CreatedBy: user.Id}
	if err := db.DB.Create(&repo).Error; err != nil {
		t.Fatalf("create repo: %v", err)
	}
	app := models.Application{Id: "app-1", Name: crypto.EncryptedString("Nextcloud"), Icon: "database", RepositoryId: repo.Id, AgentId: agent.Id, SyncStatus: models.Synced, HealthStatus: models.Healthy, Branch: "main", Path: "compose.yaml", ComposeFile: crypto.EncryptedString("services: {}"), PreviousComposeFile: crypto.EncryptedString("")}
	if err := db.DB.Create(&app).Error; err != nil {
		t.Fatalf("create app: %v", err)
	}
	oidc := models.OIDCProvider{Id: "oidc-1", Name: "Pocket ID", IssuerURL: "https://auth.example.com", ClientId: "cid", ClientSecret: crypto.EncryptedString("secret")}
	if err := db.DB.Create(&oidc).Error; err != nil {
		t.Fatalf("create oidc: %v", err)
	}
	role := models.Role{Id: "role-1", Name: "Deployer"}
	if err := db.DB.Create(&role).Error; err != nil {
		t.Fatalf("create role: %v", err)
	}
	builtInRole := models.Role{Id: "role-builtin-user", Name: "User", BuiltIn: new(models.RoleBuiltInUser)}
	if err := db.DB.Create(&builtInRole).Error; err != nil {
		t.Fatalf("create built-in role: %v", err)
	}
	token := models.APIToken{Id: "tok-1", UserId: user.Id, Name: "CI Runner", TokenHash: "hash-1", Prefix: "orca_1234", ExpiresAt: time.Now().Add(time.Hour)}
	if err := db.DB.Create(&token).Error; err != nil {
		t.Fatalf("create token: %v", err)
	}
	passkey := models.Passkey{Id: "pk-1", UserId: user.Id, CredentialId: "cred-1", Credential: crypto.EncryptedString("{}"), Name: "Work Laptop"}
	if err := db.DB.Create(&passkey).Error; err != nil {
		t.Fatalf("create passkey: %v", err)
	}

	staleName := crypto.EncryptedString("Old App Name")
	deletedAppName := crypto.EncryptedString("Retired Service")
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	entries := []models.AuditLog{
		{Id: "l-app", CreatedAt: base.Add(1 * time.Minute), UserId: &user.Id, EventType: "updated", TargetType: "application", TargetId: ptr(app.Id), TargetName: &staleName, APITokenId: ptr(token.Id)},
		{Id: "l-agent", CreatedAt: base.Add(2 * time.Minute), EventType: "rotated-token", TargetType: "agent", TargetId: ptr(agent.Id)},
		{Id: "l-repo", CreatedAt: base.Add(3 * time.Minute), EventType: "created", TargetType: "repository", TargetId: ptr(repo.Id)},
		{Id: "l-user", CreatedAt: base.Add(4 * time.Minute), EventType: "roles-updated", TargetType: "user", TargetId: ptr(user.Id)},
		{Id: "l-oidc", CreatedAt: base.Add(5 * time.Minute), EventType: "created", TargetType: "oidc-provider", TargetId: ptr(oidc.Id)},
		{Id: "l-role", CreatedAt: base.Add(6 * time.Minute), EventType: "members-updated", TargetType: "role", TargetId: ptr(role.Id)},
		{Id: "l-role-builtin", CreatedAt: base.Add(6*time.Minute + 30*time.Second), EventType: "updated", TargetType: "role", TargetId: ptr(builtInRole.Id)},
		{Id: "l-token", CreatedAt: base.Add(7 * time.Minute), EventType: "first-used-api-token", TargetType: "api-token", TargetId: ptr(token.Id), APITokenId: ptr(token.Id)},
		{Id: "l-passkey", CreatedAt: base.Add(8 * time.Minute), EventType: "passkey-added", TargetType: "passkey", TargetId: ptr(passkey.Id)},
		{Id: "l-settings", CreatedAt: base.Add(9 * time.Minute), EventType: "updated", TargetType: "settings", TargetId: ptr("release-age")},
		{Id: "l-deleted-snap", CreatedAt: base.Add(10 * time.Minute), EventType: "deleted", TargetType: "application", TargetId: ptr("app-gone"), TargetName: &deletedAppName},
		{Id: "l-deleted-legacy", CreatedAt: base.Add(11 * time.Minute), EventType: "deleted", TargetType: "agent", TargetId: ptr("agent-gone")},
	}
	for i := range entries {
		if err := db.DB.Create(&entries[i]).Error; err != nil {
			t.Fatalf("create audit log %s: %v", entries[i].Id, err)
		}
	}

	router := gin.New()
	router.GET("/api/v1/admin/audit-logs", AdminListAuditLogsHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs?limit=50", nil)
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp auditLogsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	byID := make(map[string]auditLogResponse, len(resp.Items))
	for _, item := range resp.Items {
		byID[item.Id] = item
	}

	check := func(id string, wantName, wantIcon string, wantBuiltIn models.RoleBuiltIn, wantDeleted bool, wantTokenName string) {
		t.Helper()
		item, ok := byID[id]
		if !ok {
			t.Fatalf("missing item %s", id)
		}
		gotName := ""
		if item.TargetName != nil {
			gotName = *item.TargetName
		}
		gotIcon := ""
		if item.TargetIcon != nil {
			gotIcon = *item.TargetIcon
		}
		var gotBuiltIn models.RoleBuiltIn
		if item.TargetBuiltIn != nil {
			gotBuiltIn = *item.TargetBuiltIn
		}
		gotTokenName := ""
		if item.APITokenName != nil {
			gotTokenName = *item.APITokenName
		}
		if gotName != wantName || gotIcon != wantIcon || gotBuiltIn != wantBuiltIn || item.TargetDeleted != wantDeleted || gotTokenName != wantTokenName {
			t.Errorf("%s: got (name=%q, icon=%q, builtIn=%q, deleted=%v, tokenName=%q), want (%q, %q, %q, %v, %q)",
				id, gotName, gotIcon, gotBuiltIn, item.TargetDeleted, gotTokenName, wantName, wantIcon, wantBuiltIn, wantDeleted, wantTokenName)
		}
	}

	check("l-app", "Nextcloud", "database", "", false, "CI Runner")
	check("l-agent", "Prod Node", "cloud", "", false, "")
	check("l-repo", "infra-compose", "github", "", false, "")
	check("l-user", "Alice Admin", "", "", false, "")
	check("l-oidc", "Pocket ID", "", "", false, "")
	check("l-role", "Deployer", "", "", false, "")
	check("l-role-builtin", "User", "", models.RoleBuiltInUser, false, "")
	check("l-token", "CI Runner", "", "", false, "CI Runner")
	check("l-passkey", "Work Laptop", "", "", false, "")
	check("l-settings", "", "", "", false, "")
	check("l-deleted-snap", "Retired Service", "", "", true, "")
	check("l-deleted-legacy", "", "", "", true, "")

	searchTests := []struct {
		search string
		want   []string
	}{
		{search: "nextcloud", want: []string{"l-app"}},
		{search: "prod node", want: []string{"l-agent"}},
		{search: "infra-compose", want: []string{"l-repo"}},
		{search: "pocket id", want: []string{"l-oidc"}},
		{search: "deployer", want: []string{"l-role"}},
		{search: "ci runner", want: []string{"l-token", "l-app"}},
		{search: "work laptop", want: []string{"l-passkey"}},
	}
	for _, tt := range searchTests {
		t.Run("search_"+tt.search, func(t *testing.T) {
			sw := httptest.NewRecorder()
			sreq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs?search="+url.QueryEscape(tt.search), nil)
			router.ServeHTTP(sw, sreq)
			if sw.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", sw.Code, sw.Body.String())
			}
			var sresp auditLogsResponse
			if err := json.Unmarshal(sw.Body.Bytes(), &sresp); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			got := make([]string, 0, len(sresp.Items))
			for _, item := range sresp.Items {
				got = append(got, item.Id)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("search %q: got %v, want %v", tt.search, got, tt.want)
			}
		})
	}
}

func TestAdminListAuditLogsHandler_SearchReturns500OnLookupError(t *testing.T) {
	for _, dropModel := range []struct {
		name  string
		model any
	}{
		{name: "applications", model: &models.Application{}},
		{name: "agents", model: &models.Agent{}},
	} {
		t.Run(dropModel.name, func(t *testing.T) {
			setupRoutesTestDB(t)
			gin.SetMode(gin.TestMode)

			if err := db.DB.Migrator().DropTable(dropModel.model); err != nil {
				t.Fatalf("drop table %s: %v", dropModel.name, err)
			}

			router := gin.New()
			router.GET("/api/v1/admin/audit-logs", AdminListAuditLogsHandler)

			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit-logs?search=anything", nil)
			router.ServeHTTP(w, req)

			if w.Code != http.StatusInternalServerError {
				t.Fatalf("expected 500 when %s lookup fails, got %d: %s", dropModel.name, w.Code, w.Body.String())
			}
		})
	}
}

func assertAuditTargetName(t *testing.T, eventType, targetType, targetId, wantName string) {
	t.Helper()
	audit, err := gorm.G[models.AuditLog](db.DB).
		Where("event_type = ? AND target_type = ? AND target_id = ?", eventType, targetType, targetId).
		First(t.Context())
	if err != nil {
		t.Fatalf("expected audit log (%s, %s, %s), err=%v", eventType, targetType, targetId, err)
	}
	if audit.TargetName == nil || audit.TargetName.String() != wantName {
		got := "<nil>"
		if audit.TargetName != nil {
			got = audit.TargetName.String()
		}
		t.Fatalf("audit log (%s, %s, %s) targetName=%q, want %q", eventType, targetType, targetId, got, wantName)
	}
}
