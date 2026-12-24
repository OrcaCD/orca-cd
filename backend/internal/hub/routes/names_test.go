package routes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"github.com/gin-gonic/gin"
)

func TestNamesAreTrimmed(t *testing.T) {
	type handler struct {
		method, id string
		handle     gin.HandlerFunc
		setClaims  func(c *gin.Context)
		body       map[string]any
		minLength  int
	}

	tests := map[string]func(t *testing.T) handler{
		"create agent": func(t *testing.T) handler {
			setupTestDBWithAgents(t)
			return handler{method: http.MethodPost, handle: CreateAgentHandler}
		},
		"update agent": func(t *testing.T) handler {
			setupTestDBWithAgents(t)
			agent := createTestAgentRecord(t, "Old Name", "key", models.AgentStatusOffline, nil)
			return handler{method: http.MethodPut, id: agent.Id, handle: UpdateAgentHandler}
		},
		"create application": func(t *testing.T) handler {
			setupTestDBWithApplications(t)
			application_deployer.DefaultApplicationDeployer = &stubRouteDeployer{}
			t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = nil })
			repo := seedTestRepository(t, "https://github.com/owner/trim-create")
			agent := seedTestAgent(t, "agent-trim-create")
			return handler{method: http.MethodPost, handle: CreateApplicationHandler, body: map[string]any{
				"repositoryId": repo.Id, "agentId": agent.Id, "branch": "main", "path": "docker-compose.yml",
			}}
		},
		"update application": func(t *testing.T) handler {
			setupTestDBWithApplications(t)
			repo := seedTestRepository(t, "https://github.com/owner/trim-update")
			agent := seedTestAgent(t, "agent-trim-update")
			app := seedTestApplication(t, repo.Id, agent.Id, "new name")
			return handler{method: http.MethodPut, id: app.Id, handle: UpdateApplicationHandler, body: map[string]any{
				"repositoryId": repo.Id, "agentId": agent.Id, "branch": "main", "path": "docker-compose.yml",
			}}
		},
		"create OIDC provider": func(t *testing.T) handler {
			setupTestDB(t)
			useUnrestrictedOIDCDiscoveryClient(t)
			return handler{method: http.MethodPost, handle: AdminCreateOIDCProviderHandler, body: map[string]any{
				"issuerUrl": newTestOIDCDiscoveryServer(t).URL, "clientId": "client", "clientSecret": "secret",
			}}
		},
		"update OIDC provider": func(t *testing.T) handler {
			setupTestDB(t)
			provider := createTestProvider(t, "Old Name", true)
			return handler{method: http.MethodPut, id: provider.Id, handle: AdminUpdateOIDCProviderHandler, body: map[string]any{
				"issuerUrl": provider.IssuerURL, "clientId": "client",
			}}
		},
		"create user": func(t *testing.T) handler {
			setupTestDB(t)
			return handler{method: http.MethodPost, handle: AdminCreateUserHandler, minLength: 3, body: map[string]any{"email": "new@example.com"}}
		},
		"update user": func(t *testing.T) handler {
			setupTestDB(t)
			user := createTestUser(t, "Old Name", "old@example.com", rbac.UserRoleID, "password123")
			return handler{method: http.MethodPut, id: user.Id, handle: AdminUpdateUserHandler, minLength: 3, body: map[string]any{"email": user.Email}}
		},
		"update own profile": func(t *testing.T) handler {
			setupTestDB(t)
			user := createTestUser(t, "Old Name", "old@example.com", rbac.UserRoleID, "password123")
			return handler{
				method: http.MethodPut, handle: UpdateOwnProfileHandler, minLength: 3, body: map[string]any{"email": user.Email},
				setClaims: func(c *gin.Context) { setUserClaims(t, c, &user) },
			}
		},
	}

	for name, setup := range tests {
		t.Run(name, func(t *testing.T) {
			h := setup(t)
			send := func(newName string) *httptest.ResponseRecorder {
				body := map[string]any{"name": newName}
				maps.Copy(body, h.body)
				reqBody, _ := json.Marshal(body)
				c, w := makeAuthContext(t, "user-1")
				c.Request = httptest.NewRequest(h.method, "/", bytes.NewReader(reqBody))
				c.Request.Header.Set("Content-Type", "application/json")
				c.Params = gin.Params{{Key: "id", Value: h.id}}
				if h.setClaims != nil {
					h.setClaims(c)
				}
				h.handle(c)
				return w
			}

			if w := send("    "); w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 for a blank name, got %d: %s", w.Code, w.Body.String())
			}
			if h.minLength > 0 {
				w := send("  ab  ")
				if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), fmt.Sprintf("at least %d characters", h.minLength)) {
					t.Fatalf("expected 400 with the minimum length, got %d: %s", w.Code, w.Body.String())
				}
			}

			w := send("  New Name ")
			if w.Code != http.StatusOK && w.Code != http.StatusCreated {
				t.Fatalf("expected success, got %d: %s", w.Code, w.Body.String())
			}
			var saved struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
				t.Fatalf("invalid JSON: %v", err)
			}
			if saved.Name != "New Name" {
				t.Fatalf("expected the name without spaces around it, got %q", saved.Name)
			}
		})
	}
}
