package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/seclog"
	"github.com/OrcaCD/orca-cd/internal/hub/seclog/seclogtest"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func TestOIDCCallbackHandler_ErrorParam(t *testing.T) {
	setupTestDB(t)

	router := gin.New()
	router.GET("/api/v1/auth/oidc/:id/callback", OIDCCallbackHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/prov-1/callback?error=access_denied", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d", w.Code)
	}
	loc := w.Header().Get("Location")
	if loc != "/login?error=access_denied" {
		t.Errorf("unexpected redirect: %s", loc)
	}
}

func TestOIDCCallbackHandler_MissingCodeOrState(t *testing.T) {
	setupTestDB(t)

	router := gin.New()
	router.GET("/api/v1/auth/oidc/:id/callback", OIDCCallbackHandler)

	tests := []struct {
		name  string
		query string
	}{
		{"missing both", ""},
		{"missing state", "code=abc"},
		{"missing code", "state=xyz"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			url := "/api/v1/auth/oidc/prov-1/callback"
			if tt.query != "" {
				url += "?" + tt.query
			}
			req := httptest.NewRequest(http.MethodGet, url, nil)
			router.ServeHTTP(w, req)

			if w.Code != http.StatusFound {
				t.Fatalf("expected 302, got %d", w.Code)
			}
			loc := w.Header().Get("Location")
			if loc != "/login?error=invalid_callback" {
				t.Errorf("unexpected redirect: %s", loc)
			}
		})
	}
}

func TestOIDCCallbackHandler_MissingStateCookie(t *testing.T) {
	setupTestDB(t)
	events := seclogtest.CaptureForTest(t)

	router := gin.New()
	router.GET("/api/v1/auth/oidc/:id/callback", OIDCCallbackHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/prov-1/callback?code=abc&state=xyz", nil)
	// No cookie set
	router.ServeHTTP(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d", w.Code)
	}
	loc := w.Header().Get("Location")
	if loc != "/login?error=missing_state" {
		t.Errorf("unexpected redirect: %s", loc)
	}
	if !events.Has(seclog.OIDCLoginFailed, "missing_state") {
		t.Error("expected an oidc_login_failed security event")
	}
}

func TestOIDCAuthorizeHandler_ProviderNotFound(t *testing.T) {
	setupTestDB(t)

	router := gin.New()
	router.GET("/api/v1/auth/oidc/:id/authorize", OIDCAuthorizeHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/nonexistent/authorize", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestOIDCAuthorizeHandler_ProviderUnreachable(t *testing.T) {
	setupTestDB(t)

	provider := models.OIDCProvider{Name: "Unreachable", IssuerURL: "http://127.0.0.1:1", ClientId: "client", Enabled: true}
	if err := gorm.G[models.OIDCProvider](db.DB).Create(t.Context(), &provider); err != nil {
		t.Fatalf("failed to create the provider: %v", err)
	}

	router := gin.New()
	router.GET("/api/v1/auth/oidc/:id/authorize", OIDCAuthorizeHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/"+provider.Id+"/authorize", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d: %s", w.Code, w.Body.String())
	}
	if location := w.Header().Get("Location"); location != "/login?error=authentication_failed" {
		t.Errorf("unexpected redirect to %q", location)
	}
}
