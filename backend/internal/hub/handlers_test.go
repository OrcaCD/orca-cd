package hub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/middleware"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func registerTestRoutes(t *testing.T, router *gin.Engine, cfg Config) {
	t.Helper()
	if err := RegisterRoutes(router, cfg); err != nil {
		t.Fatalf("Failed to register routes: %v", err)
	}
	hub := websocket.DefaultHub
	broker := sse.DefaultBroker
	t.Cleanup(func() {
		if hub != nil {
			hub.Shutdown()
		}
		if broker != nil {
			broker.Shutdown()
		}
	})
}

func TestRegisterRoutes_HealthEndpoint(t *testing.T) {
	router := gin.New()
	cfg := Config{AppURL: "http://localhost:8080", DisableUI: true}
	registerTestRoutes(t, router, cfg)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}

	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("expected status %q, got %q", "ok", body["status"])
	}
}

func TestRegisterRoutes_EventsEndpointDisabledInDemoMode(t *testing.T) {
	for _, demo := range []bool{false, true} {
		router := gin.New()
		registerTestRoutes(t, router, Config{AppURL: "http://localhost:8080", DisableUI: true, Demo: demo})

		registered := false
		for _, route := range router.Routes() {
			if route.Method == http.MethodGet && route.Path == "/api/v1/events" {
				registered = true
			}
		}
		if registered == demo {
			t.Errorf("demo=%v: events route registered = %v", demo, registered)
		}
	}
}

func TestContainerRateLimit_DemoLimitsEachAddress(t *testing.T) {
	for _, demo := range []bool{false, true} {
		router := gin.New()
		router.GET("/", func(c *gin.Context) {
			auth.SetUser(c, &models.User{Id: "shared-user"})
		}, newContainerRateLimit(demo), func(c *gin.Context) { c.Status(http.StatusOK) })

		request := func(address string) int {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = address + ":1234"
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			return w.Code
		}
		for request("192.0.2.1") == http.StatusOK {
		}

		want := http.StatusTooManyRequests
		if demo {
			want = http.StatusOK
		}
		if got := request("192.0.2.2"); got != want {
			t.Errorf("demo=%v: second address got %d, want %d", demo, got, want)
		}
	}
}

func TestRegisterRoutes_ContainerEndpointsRequireAuth(t *testing.T) {
	router := gin.New()
	registerTestRoutes(t, router, Config{AppURL: "http://localhost:8080", DisableUI: true})

	for _, path := range []string{
		"/api/v1/applications/app-1/containers",
		"/api/v1/applications/app-1/containers/0123456789ab/inspect",
		"/api/v1/applications/app-1/containers/0123456789ab/logs/stream",
		"/api/v1/applications/app-1/containers/0123456789ab/logs/download",
		"/api/v1/applications/app-1/containers/0123456789ab/stats/stream",
		"/api/v1/agents/agent-1/logs/stream",
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("GET %s: expected 401 without authentication, got %d", path, w.Code)
		}
	}
}

func TestRegisterRoutes_AgentUpgradeRequiresAuth(t *testing.T) {
	router := gin.New()
	registerTestRoutes(t, router, Config{AppURL: "http://localhost:8080", DisableUI: true})

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/agents/agent-1/upgrade", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 without authentication, got %d", w.Code)
	}
}

func TestRegisterRoutes_StreamingRoutesAreExemptFromTimeout(t *testing.T) {
	router := gin.New()
	registerTestRoutes(t, router, Config{AppURL: "http://localhost:8080", DisableUI: true})

	registered := make(map[string]bool)
	for _, route := range router.Routes() {
		registered[route.Path] = true
	}
	for _, pattern := range middleware.StreamingRoutePaths() {
		if !registered[pattern] {
			t.Errorf("timeout exemption %q matches no registered route", pattern)
		}
	}
	for _, route := range router.Routes() {
		if strings.HasSuffix(route.Path, "/logs/stream") || strings.HasSuffix(route.Path, "/stats/stream") || strings.HasSuffix(route.Path, "/logs/download") {
			if !slices.Contains(middleware.StreamingRoutePaths(), route.Path) {
				t.Errorf("streaming route %q is not exempt from the request timeout", route.Path)
			}
		}
	}
}

func TestRegisterRoutes_MCPEndpoint(t *testing.T) {
	tests := []struct {
		name       string
		cfg        Config
		wantStatus int
	}{
		{"enabled", Config{}, http.StatusUnauthorized},
		{"disabled", Config{DisableMCP: true}, http.StatusNotFound},
		{"demo", Config{Demo: true}, http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.cfg.AppURL = "http://localhost:8080"
			tt.cfg.DisableUI = true
			router := gin.New()
			registerTestRoutes(t, router, tt.cfg)

			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/mcp", strings.NewReader("{}")))
			if w.Code != tt.wantStatus {
				t.Errorf("expected %d, got %d", tt.wantStatus, w.Code)
			}
			if hasChallenge := w.Header().Get("WWW-Authenticate") != ""; hasChallenge != (tt.wantStatus == http.StatusUnauthorized) {
				t.Errorf("WWW-Authenticate = %q", w.Header().Get("WWW-Authenticate"))
			}

			// The OAuth routes come and go with the endpoint.
			w = httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server", nil))
			if wantMetadata := tt.wantStatus != http.StatusNotFound; (w.Code == http.StatusOK) != wantMetadata {
				t.Errorf("authorization server metadata: got %d", w.Code)
			}
		})
	}
}

func TestRegisterRoutes_OIDCEndpointsRateLimited(t *testing.T) {
	testDB, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	if err := testDB.AutoMigrate(&models.OIDCProvider{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}
	sqlDB, err := testDB.DB()
	if err != nil {
		t.Fatalf("failed to get sql db: %v", err)
	}
	db.DB = testDB
	t.Cleanup(func() {
		_ = sqlDB.Close()
		db.DB = nil
	})

	router := gin.New()
	registerTestRoutes(t, router, Config{AppURL: "http://localhost:8080", DisableUI: true})

	tests := []struct {
		name       string
		path       string
		remoteAddr string
		wantStatus int
	}{
		{"authorize", "/api/v1/auth/oidc/unknown/authorize", "192.0.2.10:1234", http.StatusNotFound},
		{"callback", "/api/v1/auth/oidc/unknown/callback?error=access_denied", "192.0.2.11:1234", http.StatusFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			do := func() int {
				w := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, tt.path, nil)
				req.RemoteAddr = tt.remoteAddr
				router.ServeHTTP(w, req)
				return w.Code
			}

			// Burst of 5 is allowed
			for i := range 5 {
				if got := do(); got != tt.wantStatus {
					t.Fatalf("request %d: expected %d, got %d", i+1, tt.wantStatus, got)
				}
			}

			if got := do(); got != http.StatusTooManyRequests {
				t.Errorf("expected 429 after burst, got %d", got)
			}
		})
	}
}

func TestRegisterRoutes_PasskeyEndpointsSharePerIPRateLimit(t *testing.T) {
	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		t.Fatal(err)
	}
	registerTestRoutes(t, router, Config{AppURL: "http://localhost:8080", DisableUI: true})
	request := func(path, remoteAddr string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/"+path, strings.NewReader("{"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "198.51.100.1")
		req.RemoteAddr = remoteAddr
		router.ServeHTTP(w, req)
		return w.Code
	}
	for range 5 {
		if status := request("passkeys/login/begin", "192.0.2.20:1234"); status != http.StatusOK {
			t.Fatalf("login begin within burst returned %d", status)
		}
		if status := request("passkeys/register/begin", "192.0.2.20:1234"); status != http.StatusBadRequest {
			t.Fatalf("registration begin within burst returned %d", status)
		}
	}
	for _, path := range []string{"setup/verify", "passkeys/login/begin", "passkeys/register/begin", "passkeys/login/finish", "passkeys/register/finish", "demo"} {
		if status := request(path, "192.0.2.20:5678"); status != http.StatusTooManyRequests {
			t.Fatalf("switching auth endpoints bypassed the shared IP limit: %s returned %d", path, status)
		}
	}
	if status := request("passkeys/login/begin", "192.0.2.21:1234"); status != http.StatusOK {
		t.Fatalf("one client's exhausted limit blocked another client: %d", status)
	}
}

func TestRegisterRoutes_DisableUI_NoStaticFiles(t *testing.T) {
	router := gin.New()
	cfg := Config{AppURL: "http://localhost:8080", DisableUI: true}
	registerTestRoutes(t, router, cfg)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 in DisableUI mode for non-API path, got %d", w.Code)
	}
}

func TestRegisterRoutes_GitHubActionsPollingHasIndependentRateLimit(t *testing.T) {
	router := gin.New()
	registerTestRoutes(t, router, Config{AppURL: "http://localhost:8080", DisableUI: true})

	request := func(method, path string) int {
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, nil)
		router.ServeHTTP(recorder, req)
		return recorder.Code
	}
	for i := range 10 {
		if got := request(http.MethodGet, "/api/v1/github-actions/triggers/test"); got != http.StatusUnauthorized {
			t.Fatalf("poll %d = %d, want 401", i+1, got)
		}
	}
	if got := request(http.MethodGet, "/api/v1/github-actions/triggers/test"); got != http.StatusTooManyRequests {
		t.Fatalf("poll after burst = %d, want 429", got)
	}
	if got := request(http.MethodPost, "/api/v1/github-actions"); got != http.StatusUnauthorized {
		t.Fatalf("deployment request = %d, want 401 after polling is rate limited", got)
	}
}
