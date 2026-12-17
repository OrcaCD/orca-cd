package hub

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/setupcode"
	"github.com/rs/zerolog"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestDefaultConfig_Valid(t *testing.T) {
	t.Setenv("APP_URL", "https://example.com")
	t.Setenv("APP_SECRET", "a-test-secret-that-is-at-least-32-chars!!")
	t.Setenv("PORT", "9090")
	t.Setenv("HOST", "127.0.0.1")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_JSON", "true")
	t.Setenv("TRUSTED_PROXIES", "10.0.0.1, 10.0.0.2")

	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != "9090" {
		t.Errorf("Port = %q, want %q", cfg.Port, "9090")
	}
	if cfg.Host != "127.0.0.1" {
		t.Errorf("Host = %q, want %q", cfg.Host, "127.0.0.1")
	}
	if cfg.LogLevel != zerolog.DebugLevel {
		t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, zerolog.DebugLevel)
	}
	if !cfg.LogJSON {
		t.Error("LogJSON = false, want true")
	}
	if cfg.AppURL != "https://example.com" {
		t.Errorf("AppURL = %q, want %q", cfg.AppURL, "https://example.com")
	}
	if len(cfg.TrustedProxies) != 2 || cfg.TrustedProxies[0] != "10.0.0.1" || cfg.TrustedProxies[1] != "10.0.0.2" {
		t.Errorf("TrustedProxies = %v, want [10.0.0.1 10.0.0.2]", cfg.TrustedProxies)
	}
}

func TestDefaultConfig_Defaults(t *testing.T) {
	t.Setenv("APP_URL", "https://example.com")
	t.Setenv("APP_SECRET", "a-test-secret-that-is-at-least-32-chars!!")
	t.Setenv("PORT", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("LOG_JSON", "")
	t.Setenv("TRUSTED_PROXIES", "")

	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != "8080" {
		t.Errorf("Port = %q, want default %q", cfg.Port, "8080")
	}
	if cfg.LogLevel != zerolog.InfoLevel {
		t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, zerolog.InfoLevel)
	}
	if cfg.LogJSON {
		t.Error("LogJSON = true, want false by default")
	}
	if len(cfg.TrustedProxies) != 0 {
		t.Errorf("TrustedProxies = %v, want empty", cfg.TrustedProxies)
	}
}

func TestDefaultConfig_LogJSON(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"true", true},
		{"TRUE", true},
		{"1", true},
		{"yes", true},
		{"false", false},
		{"0", false},
		{"invalid", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			t.Setenv("APP_URL", "https://example.com")
			t.Setenv("APP_SECRET", "a-test-secret-that-is-at-least-32-chars!!")
			t.Setenv("LOG_JSON", tt.input)

			cfg, err := DefaultConfig()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.LogJSON != tt.want {
				t.Errorf("LogJSON = %v, want %v", cfg.LogJSON, tt.want)
			}
		})
	}
}

func TestDefaultConfig_LogLevels(t *testing.T) {
	tests := []struct {
		input string
		want  zerolog.Level
	}{
		{"trace", zerolog.TraceLevel},
		{"debug", zerolog.DebugLevel},
		{"info", zerolog.InfoLevel},
		{"warn", zerolog.WarnLevel},
		{"error", zerolog.ErrorLevel},
		{"invalid", zerolog.InfoLevel},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			t.Setenv("APP_URL", "https://example.com")
			t.Setenv("APP_SECRET", "a-test-secret-that-is-at-least-32-chars!!")
			t.Setenv("LOG_LEVEL", tt.input)

			cfg, err := DefaultConfig()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.LogLevel != tt.want {
				t.Errorf("LogLevel = %v, want %v", cfg.LogLevel, tt.want)
			}
		})
	}
}

func TestDefaultConfig_TrustedProxies(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"single", "10.0.0.1", []string{"10.0.0.1"}},
		{"multiple", "10.0.0.1,10.0.0.2,10.0.0.3", []string{"10.0.0.1", "10.0.0.2", "10.0.0.3"}},
		{"spaces trimmed", " 10.0.0.1 , 10.0.0.2 ", []string{"10.0.0.1", "10.0.0.2"}},
		{"empty", "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("APP_URL", "https://example.com")
			t.Setenv("APP_SECRET", "a-test-secret-that-is-at-least-32-chars!!")
			t.Setenv("TRUSTED_PROXIES", tt.input)

			cfg, err := DefaultConfig()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(cfg.TrustedProxies) != len(tt.want) {
				t.Fatalf("TrustedProxies = %v, want %v", cfg.TrustedProxies, tt.want)
			}
			for i, proxy := range cfg.TrustedProxies {
				if proxy != tt.want[i] {
					t.Errorf("TrustedProxies[%d] = %q, want %q", i, proxy, tt.want[i])
				}
			}
		})
	}
}

func TestDefaultConfig_AllowedIPs(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"single", "203.0.113.1", []string{"203.0.113.1"}},
		{"multiple", "203.0.113.1,203.0.113.2,2001:db8::/32", []string{"203.0.113.1", "203.0.113.2", "2001:db8::/32"}},
		{"spaces trimmed", " 203.0.113.1 , 2001:db8::/32 ", []string{"203.0.113.1", "2001:db8::/32"}},
		{"empty", "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("APP_URL", "https://example.com")
			t.Setenv("APP_SECRET", "a-test-secret-that-is-at-least-32-chars!!")
			t.Setenv("ALLOWED_IPS", tt.input)

			cfg, err := DefaultConfig()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(cfg.AllowedIPs) != len(tt.want) {
				t.Fatalf("AllowedIPs = %v, want %v", cfg.AllowedIPs, tt.want)
			}
			for i, ip := range cfg.AllowedIPs {
				if ip != tt.want[i] {
					t.Errorf("AllowedIPs[%d] = %q, want %q", i, ip, tt.want[i])
				}
			}
		})
	}
}

func TestDefaultConfig_Errors(t *testing.T) {
	tests := []struct {
		name      string
		appURL    string
		appSecret string
	}{
		{"empty secret", "https://example.com", ""},
		{"short secret", "https://example.com", "tooshort"},
		{"secret exactly 31 chars", "https://example.com", "this-secret-is-31-chars-exactly"},
		{"invalid url", "not-a-url", "a-test-secret-that-is-at-least-32-chars!!"},
		{"url with path", "https://example.com/path", "a-test-secret-that-is-at-least-32-chars!!"},
		{"empty url", "", "a-test-secret-that-is-at-least-32-chars!!"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("APP_URL", tt.appURL)
			t.Setenv("APP_SECRET", tt.appSecret)

			_, err := DefaultConfig()
			if err == nil {
				t.Error("expected error, got nil")
			}
		})
	}
}

func TestDefaultConfig_SecretExactly32Chars(t *testing.T) {
	t.Setenv("APP_URL", "https://example.com")

	secret32 := "12345678901234567890123456789012"
	if len(secret32) != 32 {
		t.Fatalf("test setup error: secret length is %d", len(secret32))
	}
	t.Setenv("APP_SECRET", secret32)

	_, err := DefaultConfig()
	if err != nil {
		t.Errorf("unexpected error for 32-char secret: %v", err)
	}
}

// freePort returns a localhost address with an available TCP port.
func freePort(t *testing.T) (host, port string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to find free port: %v", err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	err = ln.Close()
	if err != nil {
		t.Fatalf("failed to close listener: %v", err)
	}
	return "127.0.0.1", strconv.Itoa(addr.Port)
}

// waitForServer polls the health endpoint until it responds or the deadline passes.
func waitForServer(t *testing.T, addr string) {
	t.Helper()
	client := &http.Client{Timeout: 500 * time.Millisecond}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get("http://" + addr + "/api/v1/health")
		if err == nil {
			err = resp.Body.Close()
			if err != nil {
				t.Fatalf("failed to close response body: %v", err)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("server did not become ready within 5 seconds")
}

func setupRecoveryTestDB(t *testing.T) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	testDB, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	if err := testDB.AutoMigrate(&models.Agent{}, &models.Repository{}, &models.Application{}, &models.ApplicationEvent{}, &models.ApplicationDeployment{}, &models.ApplicationHealthChange{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}
	sqlDB, err := testDB.DB()
	if err != nil {
		t.Fatalf("failed to get sql db: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		db.DB = nil
	})
	db.DB = testDB
	if err := crypto.Init("test-secret-that-is-long-enough-32chars"); err != nil {
		t.Fatalf("failed to init crypto: %v", err)
	}
}

func TestRecoverInterruptedState(t *testing.T) {
	setupRecoveryTestDB(t)

	repo := models.Repository{
		Name:       "owner/repo",
		Url:        "https://github.com/owner/repo",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusSyncing,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("failed to seed repo: %v", err)
	}
	lastSeen := time.Now().Add(-10 * time.Minute).UTC()
	agent := models.Agent{
		Name:     crypto.EncryptedString("test-agent"),
		KeyId:    crypto.EncryptedString("test-key"),
		Status:   models.AgentStatusOnline,
		LastSeen: &lastSeen,
	}
	if err := db.DB.Select("*").Create(&agent).Error; err != nil {
		t.Fatalf("failed to seed agent: %v", err)
	}
	app := models.Application{
		Name:         crypto.EncryptedString("test-app"),
		RepositoryId: repo.Id,
		AgentId:      agent.Id,
		SyncStatus:   models.Syncing,
		HealthStatus: models.Healthy,
		Branch:       "main",
		Path:         "deploy.yml",
		ComposeFile:  crypto.EncryptedString("services: {}\n"),
	}
	if err := db.DB.Select("*").Create(&app).Error; err != nil {
		t.Fatalf("failed to seed application: %v", err)
	}
	if err := db.DB.Create(&models.ApplicationHealthChange{
		ApplicationId: app.Id,
		Status:        models.Healthy,
		ChangedAt:     time.Now().Add(-time.Hour),
	}).Error; err != nil {
		t.Fatalf("failed to seed health change: %v", err)
	}

	requestID := "interrupted-request"
	runningEvent := models.ApplicationEvent{
		ApplicationId: app.Id,
		RequestId:     &requestID,
		Type:          models.ApplicationEventDeployment,
		Source:        models.ApplicationEventSourceManual,
		Status:        models.ApplicationEventRunning,
	}
	if err := db.DB.Create(&runningEvent).Error; err != nil {
		t.Fatalf("failed to seed running event: %v", err)
	}
	completed := time.Now()
	terminalEvent := models.ApplicationEvent{
		ApplicationId: app.Id,
		Type:          models.ApplicationEventCommitSync,
		Source:        models.ApplicationEventSourceRepositoryPolling,
		Status:        models.ApplicationEventSucceeded,
		CompletedAt:   &completed,
	}
	if err := db.DB.Create(&terminalEvent).Error; err != nil {
		t.Fatalf("failed to seed terminal event: %v", err)
	}

	nop := zerolog.Nop()
	recoverInterruptedState(t.Context(), &nop)

	var recoveredRepo models.Repository
	if err := db.DB.First(&recoveredRepo, "id = ?", repo.Id).Error; err != nil {
		t.Fatalf("failed to load repo: %v", err)
	}
	if recoveredRepo.SyncStatus != models.SyncStatusUnknown {
		t.Errorf("expected repo SyncStatus %q, got %q", models.SyncStatusUnknown, recoveredRepo.SyncStatus)
	}

	var recoveredAgent models.Agent
	if err := db.DB.First(&recoveredAgent, "id = ?", agent.Id).Error; err != nil {
		t.Fatalf("failed to load agent: %v", err)
	}
	if recoveredAgent.Status != models.AgentStatusOffline {
		t.Errorf("expected agent status %d, got %d", models.AgentStatusOffline, recoveredAgent.Status)
	}

	var recoveredApp models.Application
	if err := db.DB.First(&recoveredApp, "id = ?", app.Id).Error; err != nil {
		t.Fatalf("failed to load application: %v", err)
	}
	if recoveredApp.SyncStatus != models.OutOfSync {
		t.Errorf("expected app SyncStatus %q, got %q", models.OutOfSync, recoveredApp.SyncStatus)
	}
	if recoveredApp.HealthStatus != models.Healthy {
		t.Errorf("expected app HealthStatus to stay %q, got %q", models.Healthy, recoveredApp.HealthStatus)
	}

	var latestHealth models.ApplicationHealthChange
	if err := db.DB.Order("changed_at DESC").First(&latestHealth, "application_id = ?", app.Id).Error; err != nil {
		t.Fatalf("failed to load latest health change: %v", err)
	}
	if latestHealth.Status != models.UnknownHealth ||
		latestHealth.Reason == nil || *latestHealth.Reason != models.HealthChangeReasonAgentOffline {
		t.Errorf("expected agent offline health change, got %+v", latestHealth)
	}
	if !latestHealth.ChangedAt.Equal(lastSeen) {
		t.Errorf("expected agent to be offline since it was last seen (%v), got %v", lastSeen, latestHealth.ChangedAt)
	}

	var recoveredEvent models.ApplicationEvent
	if err := db.DB.First(&recoveredEvent, "id = ?", runningEvent.Id).Error; err != nil {
		t.Fatalf("failed to load running event: %v", err)
	}
	if recoveredEvent.Status != models.ApplicationEventFailed || recoveredEvent.CompletedAt == nil {
		t.Fatalf("expected running event failed and completed, got %+v", recoveredEvent)
	}
	if recoveredEvent.ErrorMessage == nil ||
		*recoveredEvent.ErrorMessage != "hub restarted before the operation result was received" {
		t.Errorf("unexpected recovery error message: %v", recoveredEvent.ErrorMessage)
	}

	var untouched models.ApplicationEvent
	if err := db.DB.First(&untouched, "id = ?", terminalEvent.Id).Error; err != nil {
		t.Fatalf("failed to load terminal event: %v", err)
	}
	if untouched.Status != models.ApplicationEventSucceeded || untouched.ErrorMessage != nil {
		t.Fatalf("expected terminal event unchanged, got %+v", untouched)
	}
}

func TestRecoverInterruptedState_MarksPendingDeploymentForCatchUp(t *testing.T) {
	setupRecoveryTestDB(t)

	repo := models.Repository{
		Name:       "owner/repo-catchup",
		Url:        "https://github.com/owner/repo-catchup",
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusSuccess,
		CreatedBy:  "user-1",
	}
	if err := db.DB.Select("*").Create(&repo).Error; err != nil {
		t.Fatalf("seed repo: %v", err)
	}
	agent := models.Agent{
		Name:   crypto.EncryptedString("catchup-agent"),
		KeyId:  crypto.EncryptedString("catchup-key"),
		Status: models.AgentStatusOnline,
	}
	if err := db.DB.Select("*").Create(&agent).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	app := models.Application{
		Name:         crypto.EncryptedString("catchup-app"),
		RepositoryId: repo.Id,
		AgentId:      agent.Id,
		SyncStatus:   models.Syncing,
		HealthStatus: models.UnknownHealth,
		Branch:       "main",
		Commit:       "abc1234",
		Path:         "compose.yml",
		ComposeFile:  crypto.EncryptedString("services: {}\n"),
	}
	if err := db.DB.Select("*").Create(&app).Error; err != nil {
		t.Fatalf("seed app: %v", err)
	}
	reqID := "req-interrupted-deploy"
	pendingDeploy := models.ApplicationDeployment{
		ApplicationId: app.Id,
		RequestId:     &reqID,
		Status:        models.DeploymentPending,
		Commit:        app.Commit,
		ComposeFile:   app.ComposeFile,
		Images:        []models.DeployedImage{},
	}
	if err := db.DB.Create(&pendingDeploy).Error; err != nil {
		t.Fatalf("seed pending deployment: %v", err)
	}
	linkedEvent := models.ApplicationEvent{
		ApplicationId: app.Id,
		RequestId:     &reqID,
		DeploymentId:  &pendingDeploy.Id,
		Type:          models.ApplicationEventCommitSync,
		Source:        models.ApplicationEventSourceRepositoryWebhook,
		Status:        models.ApplicationEventRunning,
	}
	if err := db.DB.Create(&linkedEvent).Error; err != nil {
		t.Fatalf("seed linked event: %v", err)
	}

	nop := zerolog.Nop()
	recoverInterruptedState(t.Context(), &nop)

	var recoveredApp models.Application
	if err := db.DB.First(&recoveredApp, "id = ?", app.Id).Error; err != nil {
		t.Fatalf("load app: %v", err)
	}
	if !recoveredApp.CatchUpPending || recoveredApp.SyncStatus != models.OutOfSync {
		t.Fatalf("expected CatchUpPending=true and OutOfSync, got %+v", recoveredApp)
	}
	var recoveredEvent models.ApplicationEvent
	if err := db.DB.First(&recoveredEvent, "id = ?", linkedEvent.Id).Error; err != nil {
		t.Fatalf("load event: %v", err)
	}
	if recoveredEvent.Status != models.ApplicationEventDeferred || recoveredEvent.CompletedAt == nil {
		t.Fatalf("expected linked event deferred, got %+v", recoveredEvent)
	}
	var remainingPending int64
	if err := db.DB.Model(&models.ApplicationDeployment{}).Where("status = ?", models.DeploymentPending).Count(&remainingPending).Error; err != nil {
		t.Fatalf("count pending: %v", err)
	}
	if remainingPending != 0 {
		t.Errorf("expected pending deployments discarded, got %d", remainingPending)
	}
}

func TestRun_GracefulShutdown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process self-signaling not supported on Windows")
	}
	t.Chdir(t.TempDir())

	host, port := freePort(t)
	cfg := Config{
		Host:      host,
		Port:      port,
		LogLevel:  zerolog.Disabled,
		AppURL:    "http://localhost:" + port,
		AppSecret: "a-test-secret-that-is-at-least-32-chars!!",
		DisableUI: true,
	}

	done := make(chan error, 1)
	go func() {
		done <- Run(cfg)
	}()

	waitForServer(t, host+":"+port)

	p, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatalf("failed to find own process: %v", err)
	}
	if err := p.Signal(os.Interrupt); err != nil {
		t.Fatalf("failed to send interrupt: %v", err)
	}

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run returned unexpected error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("Run did not shut down within 5 seconds after SIGINT")
	}
}

func TestRun_PortInUse(t *testing.T) {
	t.Chdir(t.TempDir())

	// Hold a port so ListenAndServe fails.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	defer func() {
		if err := ln.Close(); err != nil {
			t.Fatalf("failed to close listener: %v", err)
		}
	}()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)

	cfg := Config{
		Host:      "127.0.0.1",
		Port:      port,
		LogLevel:  zerolog.Disabled,
		AppURL:    "http://localhost:" + port,
		AppSecret: "a-test-secret-that-is-at-least-32-chars!!",
	}

	err = Run(cfg)
	if err == nil {
		t.Error("expected error when port is already in use, got nil")
	}
}

func TestInitSetupCode(t *testing.T) {
	t.Cleanup(setupcode.Clear)

	t.Run("arms the code without users", func(t *testing.T) {
		setupRecoveryTestDB(t)
		if err := db.DB.AutoMigrate(&models.User{}); err != nil {
			t.Fatalf("failed to migrate: %v", err)
		}
		setupcode.Clear()

		if err := initSetupCode(t.Context(), "http://localhost"); err != nil {
			t.Fatalf("initSetupCode() error: %v", err)
		}
		if setupcode.Code() == "" {
			t.Error("expected a setup code to be generated")
		}
	})

	t.Run("stays disarmed when users exist", func(t *testing.T) {
		setupRecoveryTestDB(t)
		if err := db.DB.AutoMigrate(&models.User{}); err != nil {
			t.Fatalf("failed to migrate: %v", err)
		}
		if err := db.DB.Create(&models.User{Email: "admin@example.com", Name: "Admin"}).Error; err != nil {
			t.Fatalf("failed to create user: %v", err)
		}
		setupcode.Clear()

		if err := initSetupCode(t.Context(), "http://localhost"); err != nil {
			t.Fatalf("initSetupCode() error: %v", err)
		}
		if setupcode.Code() != "" {
			t.Error("expected no setup code when users exist")
		}
	})
}
