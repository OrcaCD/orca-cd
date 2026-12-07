package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

func setupDiagnosticsDB(t *testing.T) {
	t.Helper()
	if err := crypto.Init("test-secret-that-is-long-enough-32chars"); err != nil {
		t.Fatalf("failed to init crypto: %v", err)
	}
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir(filepath.Join(dir, "data"), 0o750); err != nil {
		t.Fatalf("failed to create data dir: %v", err)
	}
	if err := db.Connect(zerolog.Nop(), zerolog.InfoLevel, false); err != nil {
		t.Fatalf("failed to connect: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
}

func TestAdminDiagnosticsHandler_ReturnsSnapshotAndDetectsIssues(t *testing.T) {
	setupDiagnosticsDB(t)

	prevCfg, prevStartedAt := getAdminDiagnosticsState()
	prevHub := websocket.DefaultHub
	prevBroker := sse.DefaultBroker
	t.Cleanup(func() {
		SetAdminDiagnosticsConfig(prevCfg)
		adminDiagnosticsConfigMu.Lock()
		diagnosticsStartedAt = prevStartedAt
		adminDiagnosticsConfigMu.Unlock()
		websocket.DefaultHub = prevHub
		sse.DefaultBroker = prevBroker
		DemoMode = false
	})

	nop := zerolog.Nop()
	wsHub := websocket.NewHub(&nop)
	t.Cleanup(wsHub.Shutdown)
	websocket.DefaultHub = wsHub

	broker := sse.NewBroker(&nop)
	t.Cleanup(broker.Shutdown)
	sse.DefaultBroker = broker

	// Seed agents: one up-to-date online, one outdated online, one offline.
	ctx := t.Context()
	agents := []models.Agent{
		{Id: "a-ok", Name: "edge-ok", Status: models.AgentStatusOnline, Version: "v0.9.0"},
		{Id: "a-old", Name: "edge-old", Status: models.AgentStatusOnline, Version: "v0.8.2"},
		{Id: "a-off", Name: "edge-off", Status: models.AgentStatusOffline, Version: "v0.1.0"},
	}
	for i := range agents {
		if err := gorm.G[models.Agent](db.DB).Create(ctx, &agents[i]); err != nil {
			t.Fatalf("create agent %s: %v", agents[i].Id, err)
		}
	}

	c1, err := wsHub.Register("a-ok", nil)
	if err != nil {
		t.Fatalf("register a-ok: %v", err)
	}
	c1.SetCapabilities([]string{websocket.CapabilityContainerMonitoring})
	c2, err := wsHub.Register("a-old", nil)
	if err != nil {
		t.Fatalf("register a-old: %v", err)
	}
	c2.SetCapabilities([]string{})

	// Seed a polling repository and a verifying deployment on an offline agent.
	interval := time.Minute
	repo := models.Repository{
		Id:              "repo-1",
		Name:            "my-repo",
		Url:             "https://example.com/repo.git",
		Provider:        models.GitHub,
		SyncType:        models.SyncTypePolling,
		PollingInterval: &interval,
	}
	if err := gorm.G[models.Repository](db.DB).Create(ctx, &repo); err != nil {
		t.Fatalf("create repo: %v", err)
	}
	app := models.Application{
		Id:           "app-1",
		Name:         "web",
		RepositoryId: repo.Id,
		AgentId:      "a-off",
		Branch:       "main",
		Path:         "compose.yml",
	}
	if err := gorm.G[models.Application](db.DB).Create(ctx, &app); err != nil {
		t.Fatalf("create app: %v", err)
	}
	dep := models.ApplicationDeployment{
		Id:            "dep-1",
		ApplicationId: app.Id,
		Status:        models.DeploymentVerifying,
		Commit:        "abc1234",
		CommitMessage: "deploy",
		ComposeFile:   "services: {}",
	}
	if err := gorm.G[models.ApplicationDeployment](db.DB).Create(ctx, &dep); err != nil {
		t.Fatalf("create deployment: %v", err)
	}

	SetAdminDiagnosticsConfig(AdminDiagnosticsConfig{
		TrustedProxiesCount:   0,
		AllowedIPsCount:       2,
		SkipAgentVersionCheck: true,
		AllowDowngrade:        false,
		Version:               "v0.9.0",
		Commit:                "abc1234",
	})
	adminDiagnosticsConfigMu.Lock()
	diagnosticsStartedAt = time.Now().UTC().Add(-2 * time.Hour)
	adminDiagnosticsConfigMu.Unlock()

	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		t.Fatalf("SetTrustedProxies: %v", err)
	}
	router.GET("/api/v1/admin/diagnostics", AdminDiagnosticsHandler)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/diagnostics", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.5")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp adminDiagnosticsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}

	if resp.Demo {
		t.Error("expected Demo=false")
	}
	if resp.Process.UptimeSeconds < 7000 {
		t.Errorf("expected uptime >= 7000s, got %d", resp.Process.UptimeSeconds)
	}
	if resp.Connections.AgentsConnected != 2 || resp.Connections.AgentsTotal != 3 {
		t.Errorf("agents connected/total = %d/%d, want 2/3", resp.Connections.AgentsConnected, resp.Connections.AgentsTotal)
	}
	if resp.Database.SizeBytes <= 0 || resp.Database.SchemaVersion <= 0 {
		t.Errorf("expected populated DB size and schema version, got %+v", resp.Database)
	}
	if resp.Database.Tables.ApplicationDeployments != 1 {
		t.Errorf("ApplicationDeployments = %d, want 1", resp.Database.Tables.ApplicationDeployments)
	}
	if resp.Workers.Poller.PollingRepos != 1 {
		t.Errorf("PollingRepos = %d, want 1", resp.Workers.Poller.PollingRepos)
	}
	if resp.Workers.HealthGate.Verifying != 1 || resp.Workers.HealthGate.WaitingForOfflineAgent != 1 {
		t.Errorf("HealthGate = %+v, want verifying=1 waiting=1", resp.Workers.HealthGate)
	}
	if !resp.Config.ProxyHeaderDetected || !resp.Config.SkipAgentVersionCheck || resp.Config.AllowedIPsCount != 2 {
		t.Errorf("unexpected config flags: %+v", resp.Config)
	}
	if len(resp.AgentIssues.OutdatedAgents) != 1 || resp.AgentIssues.OutdatedAgents[0].Name != "edge-old" {
		t.Errorf("OutdatedAgents = %+v, want [edge-old]", resp.AgentIssues.OutdatedAgents)
	}
	if len(resp.AgentIssues.MissingCapabilities) != 1 || resp.AgentIssues.MissingCapabilities[0].Name != "edge-old" {
		t.Errorf("MissingCapabilities = %+v, want [edge-old]", resp.AgentIssues.MissingCapabilities)
	}
	if len(resp.AgentIssues.IncompatibleAgents) != 0 {
		t.Errorf("expected offline agent not to be flagged as incompatible, got %+v", resp.AgentIssues.IncompatibleAgents)
	}
}

func TestAdminDiagnosticsHandler_DemoModeReturnsFixedSample(t *testing.T) {
	prevCfg, prevStartedAt := getAdminDiagnosticsState()
	t.Cleanup(func() {
		SetAdminDiagnosticsConfig(prevCfg)
		adminDiagnosticsConfigMu.Lock()
		diagnosticsStartedAt = prevStartedAt
		adminDiagnosticsConfigMu.Unlock()
		DemoMode = false
	})

	SetAdminDiagnosticsConfig(AdminDiagnosticsConfig{
		Version: "v0.9.0",
		Commit:  "deadbeef",
	})
	DemoMode = true

	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		t.Fatalf("SetTrustedProxies: %v", err)
	}
	router.GET("/api/v1/admin/diagnostics", AdminDiagnosticsHandler)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/diagnostics", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp adminDiagnosticsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if !resp.Demo {
		t.Error("expected Demo=true")
	}
	if resp.Process.GoVersion != demoGoVersion {
		t.Errorf("expected fixed demo GoVersion=%q, got %q", demoGoVersion, resp.Process.GoVersion)
	}
	if resp.Connections.AgentsConnected != 3 || resp.Connections.AgentsTotal != 3 {
		t.Errorf("unexpected demo agents: %d/%d", resp.Connections.AgentsConnected, resp.Connections.AgentsTotal)
	}
	if resp.Config.ProxyHeaderDetected || resp.Config.SkipAgentVersionCheck {
		t.Errorf("expected clean demo config flags, got %+v", resp.Config)
	}
}

func TestAdminDiagnosticsHandler_ProxyDetectionHandlesUnlistedAndTrustedProxies(t *testing.T) {
	setupDiagnosticsDB(t)

	prevCfg, prevStartedAt := getAdminDiagnosticsState()
	t.Cleanup(func() {
		SetAdminDiagnosticsConfig(prevCfg)
		adminDiagnosticsConfigMu.Lock()
		diagnosticsStartedAt = prevStartedAt
		adminDiagnosticsConfigMu.Unlock()
		DemoMode = false
	})

	SetAdminDiagnosticsConfig(AdminDiagnosticsConfig{
		TrustedProxiesCount: 1,
		Version:             "v0.9.0",
	})

	router := gin.New()
	if err := router.SetTrustedProxies([]string{"192.0.2.0/24"}); err != nil {
		t.Fatalf("SetTrustedProxies: %v", err)
	}
	router.GET("/api/v1/admin/diagnostics", AdminDiagnosticsHandler)

	// Trusted proxy forwards real client IP -> should NOT flag ProxyHeaderDetected.
	reqTrusted := httptest.NewRequest(http.MethodGet, "/api/v1/admin/diagnostics", nil)
	reqTrusted.RemoteAddr = "192.0.2.10:44321"
	reqTrusted.Header.Set("X-Forwarded-For", "203.0.113.5")
	wTrusted := httptest.NewRecorder()
	router.ServeHTTP(wTrusted, reqTrusted)
	if wTrusted.Code != http.StatusOK {
		t.Fatalf("trusted proxy: expected 200, got %d", wTrusted.Code)
	}
	var trustedResp adminDiagnosticsResponse
	if err := json.Unmarshal(wTrusted.Body.Bytes(), &trustedResp); err != nil {
		t.Fatalf("unmarshal trusted: %v", err)
	}
	if trustedResp.Config.ProxyHeaderDetected {
		t.Error("expected ProxyHeaderDetected=false when proxy IP is trusted")
	}

	// Unlisted proxy sends Forwarded / X-Real-IP -> MUST flag ProxyHeaderDetected (even with cached snapshot).
	reqUntrusted := httptest.NewRequest(http.MethodGet, "/api/v1/admin/diagnostics", nil)
	reqUntrusted.RemoteAddr = "198.51.100.2:44321"
	reqUntrusted.Header.Set("X-Real-IP", "203.0.113.5")
	wUntrusted := httptest.NewRecorder()
	router.ServeHTTP(wUntrusted, reqUntrusted)
	if wUntrusted.Code != http.StatusOK {
		t.Fatalf("untrusted proxy: expected 200, got %d", wUntrusted.Code)
	}
	var untrustedResp adminDiagnosticsResponse
	if err := json.Unmarshal(wUntrusted.Body.Bytes(), &untrustedResp); err != nil {
		t.Fatalf("unmarshal untrusted: %v", err)
	}
	if !untrustedResp.Config.ProxyHeaderDetected {
		t.Error("expected ProxyHeaderDetected=true when proxy header arrives from unlisted proxy")
	}
}
