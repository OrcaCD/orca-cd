package routes

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/OrcaCD/orca-cd/internal/shared/agenttoken"
	"github.com/OrcaCD/orca-cd/internal/version"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

const testUpdatedName = "Updated Name"

func setupTestDBWithAgents(t *testing.T) {
	t.Helper()
	setupTestDB(t)
	if err := db.DB.AutoMigrate(&models.Repository{}, &models.Agent{}, &models.Application{}, &models.AuditLog{}, &models.AgentUpdate{}); err != nil {
		t.Fatalf("failed to migrate Agent/Repository/Application/AuditLog/AgentUpdate: %v", err)
	}
	// Mirrors the partial unique index of migration 000066.
	if err := db.DB.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_updates_running ON agent_updates(agent_id) WHERE state IN ('pending', 'pulling', 'replacing')`).Error; err != nil {
		t.Fatalf("failed to create the running update index: %v", err)
	}

	log := zerolog.Nop()
	websocket.DefaultHub = websocket.NewHub(&log)
	t.Cleanup(func() { websocket.DefaultHub = nil })
}

func createTestAgentRecord(t *testing.T, name, keyId string, status models.AgentStatus, lastSeen *time.Time) models.Agent {
	t.Helper()

	agent := models.Agent{
		Name:     crypto.EncryptedString(name),
		Icon:     "server",
		KeyId:    crypto.EncryptedString(keyId),
		Status:   status,
		LastSeen: lastSeen,
	}

	if err := db.DB.WithContext(t.Context()).Create(&agent).Error; err != nil {
		t.Fatalf("failed to create agent: %v", err)
	}

	return agent
}

func createTestRepositoryRecord(t *testing.T, name, url string) models.Repository {
	t.Helper()

	repository := models.Repository{
		Name:       name,
		Url:        url,
		Provider:   models.GitHub,
		AuthMethod: models.AuthMethodNone,
		SyncType:   models.SyncTypeManual,
		SyncStatus: models.SyncStatusUnknown,
		CreatedBy:  "test-user",
	}

	if err := db.DB.WithContext(t.Context()).Create(&repository).Error; err != nil {
		t.Fatalf("failed to create repository: %v", err)
	}

	return repository
}

func createTestApplicationRecord(t *testing.T, name, repositoryId, agentId string) {
	t.Helper()

	application := models.Application{
		Name:          crypto.EncryptedString(name),
		Icon:          "box",
		RepositoryId:  repositoryId,
		AgentId:       agentId,
		SyncStatus:    models.UnknownSync,
		HealthStatus:  models.UnknownHealth,
		Branch:        "main",
		Commit:        "abc123",
		CommitMessage: "test commit",
		Path:          "/",
		ComposeFile:   crypto.EncryptedString("services: {}"),
	}

	if err := db.DB.WithContext(t.Context()).Select("*").Create(&application).Error; err != nil {
		t.Fatalf("failed to create application: %v", err)
	}
}

func TestListAgentsHandler_Empty(t *testing.T) {
	setupTestDBWithAgents(t)

	router := newAdminRouter()
	router.GET("/api/v1/agents", ListAgentsHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body []agentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(body) != 0 {
		t.Fatalf("expected 0 agents, got %d", len(body))
	}
}

func TestListAgentsHandler_ReturnsAgents(t *testing.T) {
	setupTestDBWithAgents(t)

	now := time.Now().UTC().Truncate(time.Second)
	offlineAgent := createTestAgentRecord(t, "Offline Agent", "offline-key", models.AgentStatusOffline, nil)
	errorAgentModel := createTestAgentRecord(t, "Error Agent", "error-key", models.AgentStatusError, &now)
	repository := createTestRepositoryRecord(t, "Repo", "https://github.com/orcacd/test-repo")
	createTestApplicationRecord(t, "App One", repository.Id, errorAgentModel.Id)
	createTestApplicationRecord(t, "App Two", repository.Id, errorAgentModel.Id)
	createTestApplicationRecord(t, "App Three", repository.Id, offlineAgent.Id)

	router := newAdminRouter()
	router.GET("/api/v1/agents", ListAgentsHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body []agentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(body) != 2 {
		t.Fatalf("expected 2 agents, got %d", len(body))
	}

	byName := map[string]agentResponse{}
	for _, item := range body {
		byName[item.Name] = item
	}

	offline, ok := byName["Offline Agent"]
	if !ok {
		t.Fatal("expected Offline Agent in response")
	}
	if offline.Status != agentStatusOffline {
		t.Fatalf("expected offline status %q, got %q", agentStatusOffline, offline.Status)
	}
	if offline.Icon != "server" {
		t.Fatalf("expected icon %q, got %q", "server", offline.Icon)
	}
	if offline.LastSeen != nil {
		t.Fatal("expected lastSeen=nil for Offline Agent")
	}
	if offline.AppsCount != 1 {
		t.Fatalf("expected appsCount %d, got %d", 1, offline.AppsCount)
	}

	errorAgent, ok := byName["Error Agent"]
	if !ok {
		t.Fatal("expected Error Agent in response")
	}
	if errorAgent.Status != "error" {
		t.Fatalf("expected error status %q, got %q", "error", errorAgent.Status)
	}
	if errorAgent.LastSeen == nil {
		t.Fatal("expected lastSeen to be set for Error Agent")
	}
	if errorAgent.AppsCount != 2 {
		t.Fatalf("expected appsCount %d, got %d", 2, errorAgent.AppsCount)
	}
}

func TestGetAgentHandler_Success(t *testing.T) {
	setupTestDBWithAgents(t)

	now := time.Now().UTC().Truncate(time.Second)
	agent := createTestAgentRecord(t, "My Agent", "my-key", models.AgentStatusOnline, &now)
	repository := createTestRepositoryRecord(t, "Repo", "https://github.com/orcacd/get-agent-test")
	createTestApplicationRecord(t, "My App", repository.Id, agent.Id)

	router := newAdminRouter()
	router.GET("/api/v1/agents/:id", GetAgentHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+agent.Id, nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var body agentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	if body.Id != agent.Id {
		t.Fatalf("expected id %q, got %q", agent.Id, body.Id)
	}
	if body.Name != "My Agent" {
		t.Fatalf("expected name %q, got %q", "My Agent", body.Name)
	}
	if body.Icon != "server" {
		t.Fatalf("expected icon %q, got %q", "server", body.Icon)
	}
	if body.Status != "online" {
		t.Fatalf("expected status %q, got %q", "online", body.Status)
	}
	if body.LastSeen == nil {
		t.Fatal("expected lastSeen to be set")
	}
	if body.AppsCount != 1 {
		t.Fatalf("expected appsCount %d, got %d", 1, body.AppsCount)
	}
}

func TestGetAgentHandler_NotFound(t *testing.T) {
	setupTestDBWithAgents(t)

	router := newAdminRouter()
	router.GET("/api/v1/agents/:id", GetAgentHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/missing", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGetAgentHandler_Versions(t *testing.T) {
	setupTestDBWithAgents(t)

	originalVersion := version.Version
	version.Version = "v0.8.0"
	t.Cleanup(func() { version.Version = originalVersion })

	reported := createTestAgentRecord(t, "Reported", "reported-key", models.AgentStatusOnline, nil)
	if _, err := gorm.G[models.Agent](db.DB).
		Where("id = ?", reported.Id).
		Select("Version", "DockerVersion").
		Updates(t.Context(), models.Agent{Version: "v0.7.0", DockerVersion: "28.1.1"}); err != nil {
		t.Fatalf("failed to set agent versions: %v", err)
	}
	unreported := createTestAgentRecord(t, "Unreported", "unreported-key", models.AgentStatusOffline, nil)

	router := newAdminRouter()
	router.GET("/api/v1/agents/:id", GetAgentHandler)

	get := func(id string) agentResponse {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+id, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var body agentResponse
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		return body
	}

	body := get(reported.Id)
	if body.Version == nil || *body.Version != "v0.7.0" {
		t.Fatalf("expected version v0.7.0, got %v", body.Version)
	}
	if body.DockerVersion == nil || *body.DockerVersion != "28.1.1" {
		t.Fatalf("expected docker version 28.1.1, got %v", body.DockerVersion)
	}
	if body.VersionStatus != version.AgentOutdated {
		t.Fatalf("expected versionStatus %q, got %q", version.AgentOutdated, body.VersionStatus)
	}

	body = get(unreported.Id)
	if body.Version != nil || body.DockerVersion != nil {
		t.Fatalf("expected no versions, got %v / %v", body.Version, body.DockerVersion)
	}
	if body.VersionStatus != version.AgentUnknown {
		t.Fatalf("expected versionStatus %q, got %q", version.AgentUnknown, body.VersionStatus)
	}
}

func TestCreateAgentHandler_Success(t *testing.T) {
	setupTestDBWithAgents(t)

	reqBody, _ := json.Marshal(map[string]any{"name": "New Agent", "icon": "satellite-dish"})

	router := newAdminRouter()
	router.POST("/api/v1/agents", CreateAgentHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var body agentWithTokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.Id == "" {
		t.Fatal("expected id to be set")
	}
	if body.Name != "New Agent" {
		t.Fatalf("expected name %q, got %q", "New Agent", body.Name)
	}
	if body.Icon != "satellite-dish" {
		t.Fatalf("expected icon %q, got %q", "satellite-dish", body.Icon)
	}
	if body.Status != agentStatusOffline {
		t.Fatalf("expected status %q, got %q", agentStatusOffline, body.Status)
	}
	if body.AuthToken == "" {
		t.Fatal("expected authToken to be set")
	}
	if body.AgentImage != version.AgentImage() {
		t.Fatalf("expected agentImage %q, got %q", version.AgentImage(), body.AgentImage)
	}

	jwtToken, signingPriv, mldsaPriv, err := agenttoken.Decode(body.AuthToken)
	if err != nil {
		t.Fatalf("failed to decode compound auth token: %v", err)
	}
	claims, err := auth.ValidateAgentToken(jwtToken)
	if err != nil {
		t.Fatalf("failed to validate returned auth token: %v", err)
	}
	if claims.Subject != body.Id {
		t.Fatalf("expected token subject %q, got %q", body.Id, claims.Subject)
	}
	if claims.KeyId == "" {
		t.Fatal("expected token KeyId to be set")
	}

	agent, err := gorm.G[models.Agent](db.DB).Where("id = ?", body.Id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load created agent: %v", err)
	}
	if agent.KeyId.String() == "" {
		t.Fatal("expected stored KeyId to be set")
	}
	if agent.KeyId.String() != claims.KeyId {
		t.Fatalf("expected stored KeyId %q to match token KeyId %q", agent.KeyId.String(), claims.KeyId)
	}
	if agent.Icon != "satellite-dish" {
		t.Fatalf("expected stored icon %q, got %q", "satellite-dish", agent.Icon)
	}
	if agent.SigningPublicKey == "" {
		t.Fatal("expected stored SigningPublicKey to be set")
	}
	signingPubBytes, err := base64.StdEncoding.DecodeString(agent.SigningPublicKey)
	if err != nil {
		t.Fatalf("failed to decode stored SigningPublicKey: %v", err)
	}
	if !signingPriv.Public().(ed25519.PublicKey).Equal(ed25519.PublicKey(signingPubBytes)) {
		t.Fatal("signing key encoded into the token does not match the stored SigningPublicKey")
	}
	if agent.SigningMLDSAPublicKey != base64.StdEncoding.EncodeToString(mldsaPriv.PublicKey().Bytes()) {
		t.Fatal("ML-DSA key encoded into the token does not match the stored SigningMLDSAPublicKey")
	}
}

func TestCreateAgentHandler_InvalidRequest(t *testing.T) {
	setupTestDBWithAgents(t)

	reqBody, _ := json.Marshal(map[string]any{})

	router := newAdminRouter()
	router.POST("/api/v1/agents", CreateAgentHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateAgentHandler_Success(t *testing.T) {
	setupTestDBWithAgents(t)

	agent := createTestAgentRecord(t, "Old Name", "existing-key", models.AgentStatusOffline, nil)

	reqBody, _ := json.Marshal(map[string]any{"name": testUpdatedName, "icon": "radio"})

	router := newAdminRouter()
	router.PUT("/api/v1/agents/:id", UpdateAgentHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/agents/"+agent.Id, bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	updated, err := gorm.G[models.Agent](db.DB).Where("id = ?", agent.Id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load updated agent: %v", err)
	}
	if updated.Name.String() != testUpdatedName {
		t.Fatalf("expected updated name %q, got %q", testUpdatedName, updated.Name.String())
	}
	if updated.Icon != "radio" {
		t.Fatalf("expected updated icon %q, got %q", "radio", updated.Icon)
	}
	if updated.KeyId.String() != "existing-key" {
		t.Fatalf("expected KeyId %q to stay unchanged, got %q", "existing-key", updated.KeyId.String())
	}
}

func putAgent(t *testing.T, id string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()

	reqBody, _ := json.Marshal(body)
	router := newAdminRouter()
	router.PUT("/api/v1/agents/:id", UpdateAgentHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/agents/"+id, bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	return w
}

func storedAllowedIPs(t *testing.T, id string) []string {
	t.Helper()

	agent, err := gorm.G[models.Agent](db.DB).Where("id = ?", id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load agent: %v", err)
	}
	return agent.AllowedIPs
}

func TestUpdateAgentHandler_SetsNormalizedAllowedIPs(t *testing.T) {
	setupTestDBWithAgents(t)
	agent := createTestAgentRecord(t, "Agent", "key", models.AgentStatusOffline, nil)

	w := putAgent(t, agent.Id, map[string]any{
		"name":       "Agent",
		"allowedIps": []string{" 203.0.113.5 ", "10.1.2.3/8", "203.0.113.5"},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp agentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	want := []string{"203.0.113.5", "10.0.0.0/8"}
	if !slices.Equal(resp.AllowedIPs, want) {
		t.Fatalf("expected response allowedIps %v, got %v", want, resp.AllowedIPs)
	}
	if got := storedAllowedIPs(t, agent.Id); !slices.Equal(got, want) {
		t.Fatalf("expected stored allowedIps %v, got %v", want, got)
	}
}

func TestToAgentResponse_LastIP(t *testing.T) {
	if got := toAgentResponse(&models.Agent{}, 0, nil).LastIP; got != nil {
		t.Fatalf("expected nil lastIp for an agent that never connected, got %q", *got)
	}

	got := toAgentResponse(&models.Agent{LastIP: "203.0.113.5"}, 0, nil).LastIP
	if got == nil || *got != "203.0.113.5" {
		t.Fatalf("expected lastIp 203.0.113.5, got %v", got)
	}
}

func TestUpdateAgentHandler_ClearsAllowedIPs(t *testing.T) {
	setupTestDBWithAgents(t)
	agent := createTestAgentRecord(t, "Agent", "key", models.AgentStatusOffline, nil)

	if w := putAgent(t, agent.Id, map[string]any{"name": "Agent", "allowedIps": []string{"203.0.113.5"}}); w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	w := putAgent(t, agent.Id, map[string]any{"name": "Agent", "allowedIps": []string{}})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	if got := storedAllowedIPs(t, agent.Id); len(got) != 0 {
		t.Fatalf("expected allowedIps to be cleared, got %v", got)
	}
	if !bytes.Contains(w.Body.Bytes(), []byte(`"allowedIps":[]`)) {
		t.Fatalf("expected empty allowedIps array in response, got %s", w.Body.String())
	}
}

func TestUpdateAgentHandler_OmittedAllowedIPsStayUnchanged(t *testing.T) {
	setupTestDBWithAgents(t)
	agent := createTestAgentRecord(t, "Agent", "key", models.AgentStatusOffline, nil)

	if w := putAgent(t, agent.Id, map[string]any{"name": "Agent", "allowedIps": []string{"203.0.113.5"}}); w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if w := putAgent(t, agent.Id, map[string]any{"name": testUpdatedName}); w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if w := putAgent(t, agent.Id, map[string]any{"name": testUpdatedName, "allowedIps": nil}); w.Code != http.StatusOK {
		t.Fatalf("expected 200 for null allowedIps, got %d: %s", w.Code, w.Body.String())
	}

	if got := storedAllowedIPs(t, agent.Id); !slices.Equal(got, []string{"203.0.113.5"}) {
		t.Fatalf("expected allowedIps to stay unchanged, got %v", got)
	}
}

func TestUpdateAgentHandler_InvalidAllowedIP(t *testing.T) {
	setupTestDBWithAgents(t)
	agent := createTestAgentRecord(t, "Agent", "key", models.AgentStatusOffline, nil)

	w := putAgent(t, agent.Id, map[string]any{"name": "Agent", "allowedIps": []string{"203.0.113.5", "not-an-ip"}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("not-an-ip")) {
		t.Fatalf("expected error to name the invalid entry, got %s", w.Body.String())
	}
	if got := storedAllowedIPs(t, agent.Id); len(got) != 0 {
		t.Fatalf("expected allowedIps to stay empty, got %v", got)
	}
}

func TestUpdateAgentHandler_TooManyAllowedIPs(t *testing.T) {
	setupTestDBWithAgents(t)
	agent := createTestAgentRecord(t, "Agent", "key", models.AgentStatusOffline, nil)

	ips := make([]string, 0, maxAgentAllowedIPs+1)
	for i := 0; i <= maxAgentAllowedIPs; i++ {
		ips = append(ips, fmt.Sprintf("10.0.%d.%d", i/250, i%250))
	}

	w := putAgent(t, agent.Id, map[string]any{"name": "Agent", "allowedIps": ips})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpdateAgentHandler_DisconnectsClientOutsideAllowedIPs(t *testing.T) {
	setupTestDBWithAgents(t)
	agent := createTestAgentRecord(t, "Agent", "key", models.AgentStatusOffline, nil)
	client, err := websocket.DefaultHub.RegisterFrom(agent.Id, nil, "203.0.113.9")
	if err != nil {
		t.Fatalf("register connected agent: %v", err)
	}
	t.Cleanup(func() { websocket.DefaultHub.FinishDisconnect(client) })

	w := putAgent(t, agent.Id, map[string]any{"name": "Agent", "allowedIps": []string{"203.0.113.0/24"}})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if _, ok := websocket.DefaultHub.GetClient(agent.Id); !ok {
		t.Fatal("expected client inside the allowed IPs to stay connected")
	}

	w = putAgent(t, agent.Id, map[string]any{"name": "Agent", "allowedIps": []string{"10.0.0.0/8"}})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if _, ok := websocket.DefaultHub.GetClient(agent.Id); ok {
		t.Fatal("expected client outside the allowed IPs to be disconnected")
	}
}

func TestCreateAgentHandler_WithAllowedIPs(t *testing.T) {
	setupTestDBWithAgents(t)

	reqBody, _ := json.Marshal(map[string]any{"name": "Agent", "allowedIps": []string{"192.0.2.0/24"}})
	router := newAdminRouter()
	router.POST("/api/v1/agents", CreateAgentHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
	var resp agentWithTokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if got := storedAllowedIPs(t, resp.Id); !slices.Equal(got, []string{"192.0.2.0/24"}) {
		t.Fatalf("expected stored allowedIps [192.0.2.0/24], got %v", got)
	}
}

func TestUpdateAgentHandler_NotFound(t *testing.T) {
	setupTestDBWithAgents(t)

	reqBody, _ := json.Marshal(map[string]any{"name": testUpdatedName})

	router := newAdminRouter()
	router.PUT("/api/v1/agents/:id", UpdateAgentHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/agents/missing", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestRotateAgentTokenHandler_Success(t *testing.T) {
	setupTestDBWithAgents(t)

	agent := createTestAgentRecord(t, "Rotate Me", "old-key", models.AgentStatusOffline, nil)
	repository := createTestRepositoryRecord(t, "Repo", "https://github.com/orcacd/rotate-agent-token-test")
	createTestApplicationRecord(t, "My App", repository.Id, agent.Id)
	client, err := websocket.DefaultHub.Register(agent.Id, nil)
	if err != nil {
		t.Fatalf("register connected agent: %v", err)
	}
	t.Cleanup(func() { websocket.DefaultHub.FinishDisconnect(client) })

	router := newAdminRouter()
	router.POST("/api/v1/agents/:id/rotate-token", RotateAgentTokenHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/"+agent.Id+"/rotate-token", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	select {
	case _, ok := <-client.Send:
		if ok {
			t.Fatal("expected token rotation to close the client send channel")
		}
	case <-time.After(time.Second):
		t.Fatal("token rotation did not disconnect the active client immediately")
	}

	var body agentWithTokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.Id != agent.Id {
		t.Fatalf("expected id %q, got %q", agent.Id, body.Id)
	}
	if body.Name != "Rotate Me" {
		t.Fatalf("expected name %q, got %q", "Rotate Me", body.Name)
	}
	if body.AppsCount != 1 {
		t.Fatalf("expected appsCount %d, got %d", 1, body.AppsCount)
	}
	if body.AuthToken == "" {
		t.Fatal("expected authToken to be set")
	}
	if body.AgentImage != version.AgentImage() {
		t.Fatalf("expected agentImage %q, got %q", version.AgentImage(), body.AgentImage)
	}

	jwtToken, signingPriv, mldsaPriv, err := agenttoken.Decode(body.AuthToken)
	if err != nil {
		t.Fatalf("failed to decode compound auth token: %v", err)
	}
	claims, err := auth.ValidateAgentToken(jwtToken)
	if err != nil {
		t.Fatalf("failed to validate returned auth token: %v", err)
	}
	if claims.Subject != agent.Id {
		t.Fatalf("expected token subject %q, got %q", agent.Id, claims.Subject)
	}
	if claims.KeyId == "" {
		t.Fatal("expected token KeyId to be set")
	}
	if claims.KeyId == "old-key" {
		t.Fatal("expected token KeyId to be rotated")
	}

	updated, err := gorm.G[models.Agent](db.DB).Where("id = ?", agent.Id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load updated agent: %v", err)
	}
	if updated.KeyId.String() != claims.KeyId {
		t.Fatalf("expected stored KeyId %q to match token KeyId %q", updated.KeyId.String(), claims.KeyId)
	}
	if updated.SigningPublicKey == "" {
		t.Fatal("expected stored SigningPublicKey to be set")
	}
	signingPubBytes, err := base64.StdEncoding.DecodeString(updated.SigningPublicKey)
	if err != nil {
		t.Fatalf("failed to decode stored SigningPublicKey: %v", err)
	}
	if !signingPriv.Public().(ed25519.PublicKey).Equal(ed25519.PublicKey(signingPubBytes)) {
		t.Fatal("signing key encoded into the token does not match the stored SigningPublicKey")
	}
	if updated.SigningMLDSAPublicKey != base64.StdEncoding.EncodeToString(mldsaPriv.PublicKey().Bytes()) {
		t.Fatal("ML-DSA key encoded into the token does not match the stored SigningMLDSAPublicKey")
	}
}

func TestRotateAgentTokenHandler_NotFound(t *testing.T) {
	setupTestDBWithAgents(t)

	router := newAdminRouter()
	router.POST("/api/v1/agents/:id/rotate-token", RotateAgentTokenHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/missing/rotate-token", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestDeleteAgentHandler_Success(t *testing.T) {
	setupTestDBWithAgents(t)

	agent := createTestAgentRecord(t, "Delete Me", "delete-key", models.AgentStatusOffline, nil)

	router := newAdminRouter()
	router.DELETE("/api/v1/agents/:id", DeleteAgentHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/agents/"+agent.Id, nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	_, err := gorm.G[models.Agent](db.DB).Where("id = ?", agent.Id).First(t.Context())
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected deleted agent to be missing, got err=%v", err)
	}
	assertAuditTargetName(t, "deleted", "agent", agent.Id, "Delete Me")
}

func TestDeleteAgentHandler_NotFound(t *testing.T) {
	setupTestDBWithAgents(t)

	router := newAdminRouter()
	router.DELETE("/api/v1/agents/:id", DeleteAgentHandler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/agents/missing", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestGetAgentHandler_ReportsCapabilities(t *testing.T) {
	setupTestDBWithAgents(t)

	online := createTestAgentRecord(t, "Online Agent", "online-cap-key", models.AgentStatusOnline, nil)
	offline := createTestAgentRecord(t, "Offline Agent", "offline-cap-key", models.AgentStatusOffline, nil)

	nop := zerolog.Nop()
	hub := websocket.NewHub(&nop)
	previousHub := websocket.DefaultHub
	websocket.DefaultHub = hub
	t.Cleanup(func() { websocket.DefaultHub = previousHub })

	client, err := hub.Register(online.Id, nil)
	if err != nil {
		t.Fatalf("register client: %v", err)
	}
	t.Cleanup(client.Close)
	client.SetCapabilities([]string{websocket.CapabilityContainerMonitoring, websocket.CapabilityAgentLogs})

	router := newAdminRouter()
	router.GET("/api/v1/agents/:id", GetAgentHandler)

	get := func(id string) agentResponse {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+id, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var body agentResponse
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid JSON: %v", err)
		}
		return body
	}

	want := []string{websocket.CapabilityContainerMonitoring, websocket.CapabilityAgentLogs}
	if got := get(online.Id).Capabilities; !slices.Equal(got, want) {
		t.Errorf("online capabilities = %v, want %v", got, want)
	}
	if got := get(offline.Id).Capabilities; len(got) != 0 {
		t.Errorf("offline capabilities = %v, want empty", got)
	}
}
