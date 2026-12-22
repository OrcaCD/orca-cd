package websocket

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/seclog"
	"github.com/OrcaCD/orca-cd/internal/hub/seclog/seclogtest"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/agenttoken"
	"github.com/OrcaCD/orca-cd/internal/shared/wscrypto"
	"github.com/OrcaCD/orca-cd/internal/shared/wsreject"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog"
	"google.golang.org/protobuf/proto"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func init() {
	gin.SetMode(gin.TestMode)
}

const (
	handlerTestSecret = "test-secret-that-is-long-enough-32chars"
	handlerTestURL    = "http://localhost:8080"
)

func setupHandlerTestEnv(t *testing.T) {
	t.Helper()

	if err := crypto.Init(handlerTestSecret); err != nil {
		t.Fatalf("failed to init crypto: %v", err)
	}
	if err := auth.Init(handlerTestSecret, handlerTestURL); err != nil {
		t.Fatalf("failed to init auth: %v", err)
	}

	dbPath := filepath.Join(t.TempDir(), "test.db")
	testDB, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: gormlogger.New(
			log.New(os.Stderr, "\n", log.LstdFlags),
			gormlogger.Config{
				SlowThreshold:             200 * time.Millisecond,
				LogLevel:                  gormlogger.Warn,
				IgnoreRecordNotFoundError: true,
			},
		),
	})
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	if err := testDB.AutoMigrate(&models.Agent{}, &models.AgentUpdate{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}

	sqlDB, err := testDB.DB()
	if err != nil {
		t.Fatalf("failed to get sql db: %v", err)
	}
	t.Cleanup(func() {
		pendingNotifications.Wait()
		_ = sqlDB.Close()
		db.DB = nil
	})

	db.DB = testDB
}

func createTestAgent(t *testing.T, keyId string) *models.Agent {
	t.Helper()
	agent := &models.Agent{
		Name:  crypto.EncryptedString("test-agent"),
		KeyId: crypto.EncryptedString(keyId),
	}
	if err := db.DB.Create(agent).Error; err != nil {
		t.Fatalf("failed to create agent: %v", err)
	}
	// Restore plain-text values so callers can use them directly.
	agent.Name = crypto.EncryptedString("test-agent")
	agent.KeyId = crypto.EncryptedString(keyId)
	return agent
}

type testAgentKeys struct {
	ed    ed25519.PrivateKey
	mldsa *mldsa.PrivateKey
}

func (k testAgentKeys) edPublic(t *testing.T) ed25519.PublicKey {
	t.Helper()
	publicKey, ok := k.ed.Public().(ed25519.PublicKey)
	if !ok {
		t.Fatal("unexpected Ed25519 public key type")
	}
	return publicKey
}

func newTestAgentKeys(t *testing.T) testAgentKeys {
	t.Helper()
	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	mldsaKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	return testAgentKeys{ed: edKey, mldsa: mldsaKey}
}

func issueTokenAndPersistKeyID(t *testing.T, agent *models.Agent) (authToken string, signingKeys testAgentKeys) {
	t.Helper()

	token, err := auth.GenerateAgentToken(agent)
	if err != nil {
		t.Fatalf("failed to generate token: %v", err)
	}

	if _, err := gorm.G[models.Agent](db.DB).Where("id = ?", agent.Id).Updates(t.Context(), models.Agent{
		KeyId:                 agent.KeyId,
		SigningPublicKey:      agent.SigningPublicKey,
		SigningMLDSAPublicKey: agent.SigningMLDSAPublicKey,
	}); err != nil {
		t.Fatalf("failed to persist rotated key id: %v", err)
	}

	jwtToken, signingPriv, mldsaPriv, err := agenttoken.Decode(token)
	if err != nil {
		t.Fatalf("failed to decode compound token: %v", err)
	}

	return jwtToken, testAgentKeys{ed: signingPriv, mldsa: mldsaPriv}
}

func newHandlerTestServer(t *testing.T, h *Hub) *httptest.Server {
	t.Helper()
	log := zerolog.New(os.Stderr).Level(zerolog.Disabled)
	r := gin.New()
	r.GET("/ws", WsHandler(h, &log))
	server := httptest.NewServer(r)
	t.Cleanup(func() {
		// Stop the hub before closing connections so disconnects during teardown
		// cannot start offline timers that would notify during a later test.
		h.Shutdown()
		server.CloseClientConnections()
		server.Close()
		// server.Close does not wait for hijacked WebSocket handlers. Wait until
		// every handler has released its registration (FinishDisconnect runs after
		// the handler's last DB access) so the DB cleanup cannot race with them.
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			h.mu.RLock()
			remaining := len(h.clients)
			h.mu.RUnlock()
			if remaining == 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Error("timed out waiting for WebSocket handlers to finish during cleanup")
	})
	return server
}

func dialWS(server *httptest.Server, token string) (*websocket.Conn, *http.Response, error) {
	headers := http.Header{}
	if token != "" {
		headers.Set("Authorization", token)
	}
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	return websocket.DefaultDialer.Dial(wsURL, headers)
}

// waitForOffline polls the DB until the agent status is Offline or the timeout expires.
func waitForOffline(t *testing.T, agentId string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var dbAgent models.Agent
		if err := db.DB.First(&dbAgent, "id = ?", agentId).Error; err != nil {
			return // DB may already be closed during cleanup; that's fine.
		}
		if dbAgent.Status == models.AgentStatusOffline {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("timed out waiting for agent %s to go offline", agentId)
}

func waitForUnregistered(t *testing.T, h *Hub, agentID string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !h.IsRegistered(agentID) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("timed out waiting for agent %s registration to be released", agentID)
}

func doHandshake(t *testing.T, conn *websocket.Conn, agentID string, signingKeys testAgentKeys) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Errorf("doHandshake: set deadline: %v", err)
		return
	}
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Errorf("doHandshake: read: %v", err)
		return
	}
	respondToHandshake(t, conn, data, agentID, signingKeys)
}

func respondToHandshake(t *testing.T, conn *websocket.Conn, data []byte, agentID string, signingKeys testAgentKeys) {
	t.Helper()
	serverMsg := &messages.ServerMessage{}
	if err := proto.Unmarshal(data, serverMsg); err != nil {
		t.Errorf("doHandshake: unmarshal: %v", err)
		return
	}
	init := serverMsg.GetKeyExchangeInit()
	if init == nil {
		t.Errorf("doHandshake: expected KeyExchangeInit, got %T", serverMsg.Payload)
		return
	}
	mlkemCiphertext, agentX25519Pub, _, err := wscrypto.AgentHandshake(
		init.MlkemEncapsulationKey,
		init.X25519PublicKey,
		agentID,
	)
	if err != nil {
		t.Errorf("doHandshake: AgentHandshake: %v", err)
		return
	}
	sig, mldsaSig := signHandshakeResponse(t, signingKeys, init, mlkemCiphertext, agentX25519Pub, agentID)
	respData := marshalHandshakeResponse(t, mlkemCiphertext, agentX25519Pub, sig, mldsaSig)
	if err := conn.WriteMessage(websocket.BinaryMessage, respData); err != nil {
		t.Errorf("doHandshake: send response: %v", err)
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
}

func TestWsHandler_MissingAuthHeader(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	_, resp, err := dialWS(server, "")
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err == nil {
		t.Fatal("expected dial error, got nil")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401, got %v", resp)
	}
}

func TestWsHandler_InvalidToken(t *testing.T) {
	setupHandlerTestEnv(t)
	events := seclogtest.CaptureForTest(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	_, resp, err := dialWS(server, "not-a-valid-jwt")
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err == nil {
		t.Fatal("expected dial error, got nil")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401, got %v", resp)
	}
	if !events.Has(seclog.AgentAuthFailed, "invalid_token") {
		t.Error("expected an agent_auth_failed security event")
	}
}

func TestWsHandler_AgentNotFound(t *testing.T) {
	setupHandlerTestEnv(t)
	events := seclogtest.CaptureForTest(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	// Valid token but no matching record in DB.
	ghost := &models.Agent{
		Id:    "nonexistent-agent-id",
		KeyId: crypto.EncryptedString("some-key"),
	}
	token, _ := issueTokenAndPersistKeyID(t, ghost)

	_, resp, dialErr := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if dialErr == nil {
		t.Fatal("expected dial error, got nil")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401, got %v", resp)
	}
	if !events.Has(seclog.AgentAuthFailed, "unknown_agent") {
		t.Error("expected an agent_auth_failed security event")
	}
}

func TestWsHandler_KeyIdMismatch(t *testing.T) {
	setupHandlerTestEnv(t)
	events := seclogtest.CaptureForTest(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "actual-key-id")

	// Token claims a different KeyId than what is stored.
	tokenAgent := &models.Agent{
		Id:    agent.Id,
		KeyId: crypto.EncryptedString("wrong-key-id"),
	}
	compoundToken, err := auth.GenerateAgentToken(tokenAgent)
	if err != nil {
		t.Fatalf("failed to generate token: %v", err)
	}
	token, _, _, err := agenttoken.Decode(compoundToken)
	if err != nil {
		t.Fatalf("failed to decode compound token: %v", err)
	}

	_, resp, dialErr := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if dialErr == nil {
		t.Fatal("expected dial error, got nil")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected 401, got %v", resp)
	}
	if !events.Has(seclog.AgentAuthFailed, "revoked_token") {
		t.Error("expected an agent_auth_failed security event")
	}
}

func TestWsHandler_RejectsReservedAgentBeforeUpgrade(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "reserved-key-id")
	token, _ := issueTokenAndPersistKeyID(t, agent)
	if _, err := h.Register(agent.Id, nil); err != nil {
		t.Fatalf("Register: %v", err)
	}
	t.Cleanup(func() { h.Unregister(agent.Id) })

	_, resp, dialErr := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if dialErr == nil {
		t.Fatal("expected dial error, got nil")
	}
	if resp == nil || resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409, got %v", resp)
	}
	if got := resp.Header.Get(wsreject.Header); got != wsreject.AlreadyConnected {
		t.Errorf("expected reject reason %q, got %q", wsreject.AlreadyConnected, got)
	}
}

func TestWsHandler_RejectsTokenRotatedDuringHandshake(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "old-key-id")
	token, signingPriv := issueTokenAndPersistKeyID(t, agent)
	conn, resp, err := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("expected WebSocket upgrade, got: %v", err)
	}
	defer conn.Close() //nolint:errcheck

	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set handshake read deadline: %v", err)
	}
	_, initData, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read KeyExchangeInit: %v", err)
	}
	if _, err := gorm.G[models.Agent](db.DB).
		Where("id = ?", agent.Id).
		Update(t.Context(), "key_id", crypto.EncryptedString("rotated-key-id")); err != nil {
		t.Fatalf("rotate key during handshake: %v", err)
	}

	respondToHandshake(t, conn, initData, agent.Id, signingPriv)
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set close read deadline: %v", err)
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("expected revoked connection to be closed")
	}
	waitForUnregistered(t, h, agent.Id)
}

func setAllowedIPs(t *testing.T, agentID string, ips []string) {
	t.Helper()
	if _, err := gorm.G[models.Agent](db.DB).
		Where("id = ?", agentID).
		Select("allowed_ips").
		Updates(t.Context(), models.Agent{AllowedIPs: ips}); err != nil {
		t.Fatalf("set allowed ips: %v", err)
	}
}

func TestWsHandler_RejectsIPOutsideAllowedIPs(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "ip-key-id")
	token, _ := issueTokenAndPersistKeyID(t, agent)
	setAllowedIPs(t, agent.Id, []string{"10.0.0.0/8", "2001:db8::/32"})

	_, resp, dialErr := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if dialErr == nil {
		t.Fatal("expected dial error, got nil")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403, got %v", resp)
	}
	if got := resp.Header.Get(wsreject.Header); got != wsreject.IPNotAllowed {
		t.Errorf("expected reject reason %q, got %q", wsreject.IPNotAllowed, got)
	}
	if h.IsRegistered(agent.Id) {
		t.Error("expected rejected agent to not be registered")
	}
}

func storedLastIP(t *testing.T, agentID string) string {
	t.Helper()
	agent, err := gorm.G[models.Agent](db.DB).Where("id = ?", agentID).First(t.Context())
	if err != nil {
		t.Fatalf("load agent: %v", err)
	}
	return agent.LastIP
}

func TestWsHandler_RecordsLastIPOfRejectedConnection(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "last-ip-rejected-key-id")
	token, _ := issueTokenAndPersistKeyID(t, agent)
	setAllowedIPs(t, agent.Id, []string{"10.0.0.0/8"})

	_, resp, dialErr := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if dialErr == nil {
		t.Fatal("expected dial error, got nil")
	}
	if got := storedLastIP(t, agent.Id); got != "127.0.0.1" {
		t.Errorf("expected last IP 127.0.0.1, got %q", got)
	}
}

func TestWsHandler_RecordsLastIPOfAcceptedConnection(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "last-ip-accepted-key-id")
	token, signingPriv := issueTokenAndPersistKeyID(t, agent)

	conn, resp, err := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("expected successful WS connection, got: %v", err)
	}
	defer conn.Close() //nolint:errcheck
	doHandshake(t, conn, agent.Id, signingPriv)

	deadline := time.Now().Add(2 * time.Second)
	for storedLastIP(t, agent.Id) == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := storedLastIP(t, agent.Id); got != "127.0.0.1" {
		t.Errorf("expected last IP 127.0.0.1, got %q", got)
	}
}

func TestWsHandler_AcceptsIPInsideAllowedIPs(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "ip-ok-key-id")
	token, signingPriv := issueTokenAndPersistKeyID(t, agent)
	setAllowedIPs(t, agent.Id, []string{"192.0.2.1", "127.0.0.0/8"})

	conn, resp, err := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("expected successful WS connection, got: %v", err)
	}
	defer conn.Close() //nolint:errcheck
	doHandshake(t, conn, agent.Id, signingPriv)

	deadline := time.Now().Add(2 * time.Second)
	for !h.IsRegistered(agent.Id) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	client, ok := h.GetClient(agent.Id)
	if !ok {
		t.Fatal("expected agent to be registered")
	}
	if got := client.RemoteIP(); got != "127.0.0.1" {
		t.Errorf("expected remote IP 127.0.0.1, got %q", got)
	}
}

func TestWsHandler_RejectsAllowedIPsChangedDuringHandshake(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "ip-race-key-id")
	token, signingPriv := issueTokenAndPersistKeyID(t, agent)
	conn, resp, err := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("expected WebSocket upgrade, got: %v", err)
	}
	defer conn.Close() //nolint:errcheck

	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatalf("set handshake read deadline: %v", err)
	}
	_, initData, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read KeyExchangeInit: %v", err)
	}
	setAllowedIPs(t, agent.Id, []string{"10.0.0.0/8"})

	respondToHandshake(t, conn, initData, agent.Id, signingPriv)
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set close read deadline: %v", err)
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("expected connection to be closed")
	}
	waitForUnregistered(t, h, agent.Id)
}

func TestWsHandler_Success_ReceivesPing(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "key-id-1")
	token, signingPriv := issueTokenAndPersistKeyID(t, agent)

	conn, resp, err := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("expected successful WS connection, got: %v", err)
	}
	doHandshake(t, conn, agent.Id, signingPriv)

	// Wait for the server to register the client (with timeout).
	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{
			Ping: &messages.PingRequest{Timestamp: 12345},
		},
	}
	var sent bool
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if sent = h.Send(agent.Id, msg); sent {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !sent {
		conn.Close() //nolint:errcheck,gosec
		t.Fatal("timed out waiting for agent to register in hub")
	}

	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		conn.Close() //nolint:errcheck,gosec
		t.Fatalf("failed to set read deadline: %v", err)
	}
	_, data, err := conn.ReadMessage()
	if err != nil {
		conn.Close() //nolint:errcheck,gosec
		t.Fatalf("failed to read message: %v", err)
	}

	received := &messages.ServerMessage{}
	if err := proto.Unmarshal(data, received); err != nil {
		conn.Close() //nolint:errcheck,gosec
		t.Fatalf("failed to unmarshal message: %v", err)
	}
	if received.GetPing().Timestamp != 12345 {
		t.Errorf("expected timestamp 12345, got %d", received.GetPing().Timestamp)
	}

	// Close and wait for the handler goroutine to finish its deferred DB update.
	conn.Close() //nolint:errcheck,gosec
	waitForOffline(t, agent.Id)
}

func TestWsHandler_HandlesPong(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "key-id-2")
	token, signingPriv := issueTokenAndPersistKeyID(t, agent)

	conn, resp, err := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("expected successful WS connection, got: %v", err)
	}
	doHandshake(t, conn, agent.Id, signingPriv)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		h.mu.RLock()
		_, ok := h.clients[agent.Id]
		h.mu.RUnlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	// last_seen is already set on connect. Wait for that write, then reset it to
	// an old value so only the pong can bring it up to date.
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var dbAgent models.Agent
		if err := db.DB.First(&dbAgent, "id = ?", agent.Id).Error; err != nil {
			conn.Close() //nolint:errcheck,gosec
			t.Fatalf("failed to query agent: %v", err)
		}
		if dbAgent.Status == models.AgentStatusOnline && dbAgent.LastSeen != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	staleTime := time.Now().Add(-time.Hour)
	if err := db.DB.Model(&models.Agent{}).Where("id = ?", agent.Id).Update("last_seen", staleTime).Error; err != nil {
		conn.Close() //nolint:errcheck,gosec
		t.Fatalf("failed to reset last_seen: %v", err)
	}

	// The agent-reported timestamp is far in the past; the hub must ignore it.
	pongMsg := &messages.ClientMessage{
		Payload: &messages.ClientMessage_Pong{
			Pong: &messages.PongResponse{Timestamp: time.Now().Add(-24 * time.Hour).UnixMilli()},
		},
	}
	sentAt := time.Now()
	data, err := proto.Marshal(pongMsg)
	if err != nil {
		conn.Close() //nolint:errcheck,gosec
		t.Fatalf("failed to marshal pong: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, data); err != nil {
		conn.Close() //nolint:errcheck,gosec
		t.Fatalf("failed to send pong: %v", err)
	}

	var lastSeen *time.Time
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var dbAgent models.Agent
		if err := db.DB.First(&dbAgent, "id = ?", agent.Id).Error; err != nil {
			conn.Close() //nolint:errcheck,gosec
			t.Fatalf("failed to query agent: %v", err)
		}
		if dbAgent.LastSeen != nil && !dbAgent.LastSeen.Before(sentAt) {
			lastSeen = dbAgent.LastSeen
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if lastSeen == nil {
		t.Error("expected last_seen to be updated after pong")
	}

	// Close and wait for the handler goroutine to finish its deferred DB update.
	conn.Close() //nolint:errcheck,gosec
	waitForOffline(t, agent.Id)
}

func TestHandleClientMessage_DropsUnencryptedNonPong(t *testing.T) {
	log := testLogger()
	client := &Client{Id: "test", Send: make(chan *messages.ServerMessage, 1)}
	// KeyExchangeResponse is neither encrypted nor a Pong — must be dropped silently.
	msg := &messages.ClientMessage{
		Payload: &messages.ClientMessage_KeyExchangeResponse{
			KeyExchangeResponse: &messages.KeyExchangeResponse{},
		},
	}
	handleClientMessage(t.Context(), client, msg, &log)
	if len(client.Send) != 0 {
		t.Errorf("expected unencrypted non-pong message to be dropped, got %d outgoing messages", len(client.Send))
	}
}

func newAgentTestSession(t *testing.T) *wscrypto.Session {
	t.Helper()
	session, err := wscrypto.NewSession(make([]byte, 32), wscrypto.RoleAgent)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	return session
}

func TestHandleClientMessage_DecryptError(t *testing.T) {
	log := testLogger()
	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleHub)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	client := &Client{Id: "test", Send: make(chan *messages.ServerMessage, 1), session: session}
	msg := &messages.ClientMessage{
		Payload: &messages.ClientMessage_EncryptedPayload{
			EncryptedPayload: &messages.EncryptedPayload{
				Nonce:      make([]byte, 32),
				Ciphertext: []byte{0x01, 0x02}, // invalid ciphertext — auth tag will fail
			},
		},
	}
	handleClientMessage(t.Context(), client, msg, &log) // must return without panic
}

func TestHandleClientMessage_DoublyEncrypted(t *testing.T) {
	log := testLogger()
	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleHub)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	client := &Client{Id: "test", Send: make(chan *messages.ServerMessage, 1), session: session}

	// Encrypt a message whose inner payload is itself an EncryptedPayload.
	innerMsg := &messages.ClientMessage{
		Payload: &messages.ClientMessage_EncryptedPayload{
			EncryptedPayload: &messages.EncryptedPayload{Nonce: make([]byte, 32), Ciphertext: []byte{0x01}},
		},
	}
	env, err := newAgentTestSession(t).Encrypt(innerMsg)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	msg := &messages.ClientMessage{
		Payload: &messages.ClientMessage_EncryptedPayload{EncryptedPayload: env},
	}
	handleClientMessage(t.Context(), client, msg, &log) // doubly-encrypted — must be dropped
}

func TestHandleClientMessage_EncryptedUnknownPayload(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleHub)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	client := &Client{Id: "test", Send: make(chan *messages.ServerMessage, 1), session: session}

	// Encrypt a message type that falls into the default switch branch.
	innerMsg := &messages.ClientMessage{
		Payload: &messages.ClientMessage_KeyExchangeResponse{
			KeyExchangeResponse: &messages.KeyExchangeResponse{},
		},
	}
	env, err := newAgentTestSession(t).Encrypt(innerMsg)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	msg := &messages.ClientMessage{
		Payload: &messages.ClientMessage_EncryptedPayload{EncryptedPayload: env},
	}
	handleClientMessage(t.Context(), client, msg, &log) // hits the "unknown message type" default case
}

func TestWsHandler_AgentMarkedOfflineOnDisconnect(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "key-id-3")
	token, signingPriv := issueTokenAndPersistKeyID(t, agent)

	conn, resp, err := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("expected successful WS connection, got: %v", err)
	}
	doHandshake(t, conn, agent.Id, signingPriv)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		h.mu.RLock()
		_, ok := h.clients[agent.Id]
		h.mu.RUnlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	conn.Close() //nolint:errcheck,gosec

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var dbAgent models.Agent
		if err := db.DB.First(&dbAgent, "id = ?", agent.Id).Error; err != nil {
			t.Fatalf("failed to query agent: %v", err)
		}
		if dbAgent.Status == models.AgentStatusOffline {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("expected agent status to be Offline after disconnect")
}

func TestWsHandler_PublishesAgentUpdatesOnConnectAndDisconnect(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()

	broker := sse.NewBroker(&log)
	previousBroker := sse.DefaultBroker
	sse.DefaultBroker = broker
	t.Cleanup(func() { sse.DefaultBroker = previousBroker })
	connID, events := broker.Subscribe()
	t.Cleanup(func() { broker.Unsubscribe(connID) })

	waitForAgentsUpdate := func(what string) {
		t.Helper()
		timeout := time.After(2 * time.Second)
		for {
			select {
			case event := <-events:
				if slices.Contains(event.URLs(), sse.TopicAgents.URL()) {
					return
				}
			case <-timeout:
				t.Fatalf("timed out waiting for agents SSE update after %s", what)
			}
		}
	}
	loadAgent := func(id string) models.Agent {
		t.Helper()
		var dbAgent models.Agent
		if err := db.DB.First(&dbAgent, "id = ?", id).Error; err != nil {
			t.Fatalf("failed to query agent: %v", err)
		}
		return dbAgent
	}

	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "key-id-sse")
	token, signingPriv := issueTokenAndPersistKeyID(t, agent)

	beforeConnect := time.Now().Add(-time.Second)
	conn, resp, err := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("expected successful WS connection, got: %v", err)
	}
	doHandshake(t, conn, agent.Id, signingPriv)

	waitForAgentsUpdate("connect")
	connected := loadAgent(agent.Id)
	if connected.Status != models.AgentStatusOnline {
		t.Errorf("expected agent status Online after connect, got %d", connected.Status)
	}
	if connected.LastSeen == nil || connected.LastSeen.Before(beforeConnect) {
		t.Errorf("expected last_seen to be set on connect, got %v", connected.LastSeen)
	}

	conn.Close() //nolint:errcheck,gosec

	waitForAgentsUpdate("disconnect")
	if status := loadAgent(agent.Id).Status; status != models.AgentStatusOffline {
		t.Errorf("expected agent status Offline when disconnect update is published, got %d", status)
	}
}

func TestWsHandler_ServerDisconnectFinishesRegistration(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "key-server-disconnect")
	token, signingPriv := issueTokenAndPersistKeyID(t, agent)
	conn, resp, err := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("expected successful WS connection, got: %v", err)
	}
	defer conn.Close() //nolint:errcheck
	doHandshake(t, conn, agent.Id, signingPriv)

	var client *Client
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if current, ok := h.GetClient(agent.Id); ok {
			client = current
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if client == nil {
		t.Fatal("agent was not registered")
	}

	h.BeginDisconnect(client)
	waitForOffline(t, agent.Id)
	waitForUnregistered(t, h, agent.Id)
}

// MockConn implements a subset of websocket.Conn for testing handshake errors.
type MockConn struct {
	readErr      error
	writeErr     error
	readDeadErr  error
	writeDeadErr error
	messages     [][]byte
	readIndex    int
}

func (m *MockConn) ReadMessage() (messageType int, data []byte, err error) {
	if m.readErr != nil {
		return 0, nil, m.readErr
	}
	if m.readIndex >= len(m.messages) {
		return 0, nil, websocket.ErrCloseSent
	}
	data = m.messages[m.readIndex]
	m.readIndex++
	return websocket.BinaryMessage, data, nil
}

func (m *MockConn) WriteMessage(messageType int, data []byte) error {
	return m.writeErr
}

func (m *MockConn) SetReadDeadline(t time.Time) error {
	return m.readDeadErr
}

func (m *MockConn) SetWriteDeadline(t time.Time) error {
	return m.writeDeadErr
}

func (m *MockConn) Close() error {
	return nil
}

func TestWsHandler_SendsAgentSettingsOnConnect(t *testing.T) {
	setupHandlerTestEnv(t)

	// Also migrate Application and Repository tables so the FindApplications query
	// succeeds and the else-branch (h.SendAgentSettings) is exercised.
	if err := db.DB.AutoMigrate(&models.Repository{}, &models.Application{}, &models.ApplicationDeployment{}, &models.Settings{}); err != nil {
		t.Fatalf("migrate Application: %v", err)
	}

	log := testLogger()
	h := NewHub(&log)
	server := newHandlerTestServer(t, h)

	agent := createTestAgent(t, "key-sa-1")
	token, signingPriv := issueTokenAndPersistKeyID(t, agent)

	conn, resp, err := dialWS(server, token)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("expected successful WS connection, got: %v", err)
	}
	doHandshake(t, conn, agent.Id, signingPriv)

	// The WsHandler sends an encrypted AgentSettings message immediately after
	// registration. Read and discard it to verify the code path was reached.
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		conn.Close() //nolint:errcheck,gosec
		t.Fatalf("set read deadline: %v", err)
	}
	_, data, err := conn.ReadMessage()
	if err != nil {
		conn.Close() //nolint:errcheck,gosec
		t.Fatalf("expected AgentSettings message: %v", err)
	}
	if len(data) == 0 {
		t.Error("expected non-empty AgentSettings message")
	}

	conn.Close() //nolint:errcheck,gosec
	waitForOffline(t, agent.Id)
}

func TestHandleAgentInfo_NotifiesReadyOnlyWhenDockerReachable(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	h := NewHub(&log)
	agent := createTestAgent(t, "key-ready-1")

	client, err := h.Register(agent.Id, nil)
	if err != nil {
		t.Fatalf("register client: %v", err)
	}
	defer h.Unregister(agent.Id)

	var readyCalls []string
	h.SetOnAgentReady(func(id string) {
		readyCalls = append(readyCalls, id)
	})

	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Version: "v1.0.0", DockerUnreachable: true}, &log)
	if h.IsAgentReady(agent.Id) {
		t.Error("expected IsAgentReady=false when Docker is unreachable")
	}
	if len(readyCalls) != 0 {
		t.Errorf("expected no onAgentReady callback while Docker unreachable, got %v", readyCalls)
	}

	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Version: "v1.0.0", DockerVersion: "28.0.0", DockerUnreachable: false}, &log)
	if !h.IsAgentReady(agent.Id) {
		t.Error("expected IsAgentReady=true after Docker becomes reachable")
	}
	if len(readyCalls) != 1 || readyCalls[0] != agent.Id {
		t.Errorf("expected onAgentReady([%s]), got %v", agent.Id, readyCalls)
	}
}

func signHandshakeResponse(t *testing.T, keys testAgentKeys, init *messages.KeyExchangeInit, mlkemCiphertext, agentX25519PubKey []byte, agentID string) (signature, mldsaSignature []byte) {
	t.Helper()
	payload := wscrypto.AgentResponseSignaturePayload(init.GetMlkemEncapsulationKey(), init.GetX25519PublicKey(), mlkemCiphertext, agentX25519PubKey, agentID)
	mldsaSignature, err := keys.mldsa.Sign(nil, payload, nil)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	return ed25519.Sign(keys.ed, payload), mldsaSignature
}

func TestPerformHandshake_WriteDeadlineError(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	conn := &MockConn{writeDeadErr: errors.New("failed to set write deadline")}
	agentSigningPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	session, err := performHandshake(conn, "test-agent-id", agentSigningPub, nil, &log)
	if err == nil {
		t.Error("expected error from SetWriteDeadline, got nil")
	}
	if session != nil {
		t.Error("expected nil session on error")
	}
	if !strings.Contains(err.Error(), "write deadline") {
		t.Errorf("expected deadline error message, got: %v", err)
	}
}

func TestPerformHandshake_WriteMessageError(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	conn := &MockConn{writeErr: errors.New("failed to write message")}
	agentSigningPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	session, err := performHandshake(conn, "test-agent-id", agentSigningPub, nil, &log)
	if err == nil {
		t.Error("expected error from WriteMessage, got nil")
	}
	if session != nil {
		t.Error("expected nil session on error")
	}
	if !strings.Contains(err.Error(), "write") {
		t.Errorf("expected write error, got: %v", err)
	}
}

func TestPerformHandshake_ReadDeadlineError(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	conn := &MockConn{readDeadErr: errors.New("failed to set read deadline")}
	agentSigningPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	session, err := performHandshake(conn, "test-agent-id", agentSigningPub, nil, &log)
	if err == nil {
		t.Error("expected error from SetReadDeadline, got nil")
	}
	if session != nil {
		t.Error("expected nil session on error")
	}
	if !strings.Contains(err.Error(), "read deadline") {
		t.Errorf("expected deadline error message, got: %v", err)
	}
}

func TestPerformHandshake_ReadMessageError(t *testing.T) {
	log := testLogger()
	conn := &MockConn{readErr: errors.New("connection closed")}
	agentSigningPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	session, err := performHandshake(conn, "test-agent-id", agentSigningPub, nil, &log)
	if err == nil {
		t.Error("expected error from ReadMessage, got nil")
	}
	if session != nil {
		t.Error("expected nil session on error")
	}
}

func TestPerformHandshake_UnmarshalError(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()
	conn := &MockConn{
		messages: [][]byte{{0xFF, 0xFF, 0xFF, 0xFF}},
	}
	agentSigningPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	session, err := performHandshake(conn, "test-agent-id", agentSigningPub, nil, &log)
	if err == nil {
		t.Error("expected error from proto.Unmarshal, got nil")
	}
	if session != nil {
		t.Error("expected nil session on error")
	}
}

func TestPerformHandshake_InvalidResponseType(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()

	// Send a valid ClientMessage with wrong payload type (Pong instead of KeyExchangeResponse)
	wrongMsg := &messages.ClientMessage{
		Payload: &messages.ClientMessage_Pong{
			Pong: &messages.PongResponse{Timestamp: 123},
		},
	}
	data, err := proto.Marshal(wrongMsg)
	if err != nil {
		t.Fatalf("failed to marshal test message: %v", err)
	}

	conn := &MockConn{
		messages: [][]byte{data},
	}
	agentSigningPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	session, err := performHandshake(conn, "test-agent-id", agentSigningPub, nil, &log)
	if err == nil {
		t.Error("expected error for invalid response type, got nil")
	}
	if session != nil {
		t.Error("expected nil session on error")
	}
	if !strings.Contains(err.Error(), "KeyExchangeResponse") {
		t.Errorf("expected error mentioning KeyExchangeResponse, got: %v", err)
	}
}

func TestPerformHandshake_DerivationError(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()

	keys := newTestAgentKeys(t)

	// Send KeyExchangeResponse with invalid ciphertext (too short, will fail MLKEM decapsulation),
	// but a correctly computed signature over it so the derivation error (not a
	// signature error) is what's actually exercised.
	invalidCiphertext := []byte{0x00}
	agentX25519Pub := make([]byte, 32)
	conn := &respondingConn{respond: func(written []byte) []byte {
		init := unmarshalHandshakeInit(t, written)
		sig, mldsaSig := signHandshakeResponse(t, keys, init, invalidCiphertext, agentX25519Pub, "test-agent-id")
		return marshalHandshakeResponse(t, invalidCiphertext, agentX25519Pub, sig, mldsaSig)
	}}

	session, err := performHandshake(conn, "test-agent-id", keys.edPublic(t), keys.mldsa.PublicKey(), &log)
	if err == nil {
		t.Error("expected error from key derivation, got nil")
	}
	if session != nil {
		t.Error("expected nil session on error")
	}
}

func TestPerformHandshake_Success(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()

	agentID := "test-agent-id"
	keys := newTestAgentKeys(t)

	conn := &respondingConn{respond: func(written []byte) []byte {
		return answerHandshake(t, written, keys, agentID)
	}}

	session, err := performHandshake(conn, agentID, keys.edPublic(t), keys.mldsa.PublicKey(), &log)
	if err != nil {
		t.Fatalf("performHandshake failed: %v", err)
	}
	if session == nil {
		t.Fatal("expected non-nil session")
	}
}

func unmarshalHandshakeInit(t *testing.T, data []byte) *messages.KeyExchangeInit {
	t.Helper()
	msg := &messages.ServerMessage{}
	if err := proto.Unmarshal(data, msg); err != nil {
		t.Fatalf("unmarshal init: %v", err)
	}
	return msg.GetKeyExchangeInit()
}

func marshalHandshakeResponse(t *testing.T, mlkemCiphertext, agentX25519PubKey, signature, mldsaSignature []byte) []byte {
	t.Helper()
	data, err := proto.Marshal(&messages.ClientMessage{
		Payload: &messages.ClientMessage_KeyExchangeResponse{
			KeyExchangeResponse: &messages.KeyExchangeResponse{
				MlkemCiphertext:      mlkemCiphertext,
				AgentX25519PublicKey: agentX25519PubKey,
				AgentSignature:       signature,
				AgentMldsaSignature:  mldsaSignature,
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	return data
}

func answerHandshake(t *testing.T, written []byte, keys testAgentKeys, agentID string) []byte {
	t.Helper()
	init := unmarshalHandshakeInit(t, written)
	mlkemCiphertext, agentX25519Pub, _, err := wscrypto.AgentHandshake(init.GetMlkemEncapsulationKey(), init.GetX25519PublicKey(), agentID)
	if err != nil {
		t.Fatalf("AgentHandshake failed: %v", err)
	}
	sig, mldsaSig := signHandshakeResponse(t, keys, init, mlkemCiphertext, agentX25519Pub, agentID)
	return marshalHandshakeResponse(t, mlkemCiphertext, agentX25519Pub, sig, mldsaSig)
}

type respondingConn struct {
	MockConn
	respond func(written []byte) []byte
	written []byte
}

func (c *respondingConn) WriteMessage(messageType int, data []byte) error {
	c.written = data
	return nil
}

func (c *respondingConn) ReadMessage() (messageType int, data []byte, err error) {
	return websocket.BinaryMessage, c.respond(c.written), nil
}

func TestPerformHandshake_RejectsReplayedResponse(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()

	agentID := "test-agent-id"
	keys := newTestAgentKeys(t)

	var recorded []byte
	conn := &respondingConn{respond: func(written []byte) []byte {
		recorded = answerHandshake(t, written, keys, agentID)
		return recorded
	}}

	if _, err := performHandshake(conn, agentID, keys.edPublic(t), keys.mldsa.PublicKey(), &log); err != nil {
		t.Fatalf("first handshake failed: %v", err)
	}

	session, err := performHandshake(&MockConn{messages: [][]byte{recorded}}, agentID, keys.edPublic(t), keys.mldsa.PublicKey(), &log)
	if err == nil {
		t.Fatal("expected replayed response to be rejected")
	}
	if session != nil {
		t.Error("expected nil session on error")
	}
}

func TestPerformHandshake_RejectsBadAgentMLDSASignature(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()

	agentID := "test-agent-id"
	keys := newTestAgentKeys(t)
	wrongKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	for name, sign := range map[string]func([]byte) []byte{
		"missing": func([]byte) []byte { return nil },
		"wrong key": func(payload []byte) []byte {
			sig, err := wrongKey.Sign(nil, payload, nil)
			if err != nil {
				t.Fatalf("Sign: %v", err)
			}
			return sig
		},
	} {
		t.Run(name, func(t *testing.T) {
			conn := &respondingConn{respond: func(written []byte) []byte {
				msg := &messages.ClientMessage{}
				if err := proto.Unmarshal(answerHandshake(t, written, keys, agentID), msg); err != nil {
					t.Fatalf("unmarshal response: %v", err)
				}
				resp := msg.GetKeyExchangeResponse()
				init := unmarshalHandshakeInit(t, written)
				resp.AgentMldsaSignature = sign(wscrypto.AgentResponseSignaturePayload(init.GetMlkemEncapsulationKey(), init.GetX25519PublicKey(), resp.MlkemCiphertext, resp.AgentX25519PublicKey, agentID))
				data, err := proto.Marshal(msg)
				if err != nil {
					t.Fatalf("marshal response: %v", err)
				}
				return data
			}}

			session, err := performHandshake(conn, agentID, keys.edPublic(t), keys.mldsa.PublicKey(), &log)
			if err == nil {
				t.Fatal("expected error for bad agent ML-DSA signature")
			}
			if session != nil {
				t.Error("expected nil session on error")
			}
		})
	}
}

func TestPerformHandshake_InvalidAgentSignature(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()

	agentID := "test-agent-id"
	hubKeys, err := wscrypto.GenerateHubKeys()
	if err != nil {
		t.Fatalf("failed to generate hub keys: %v", err)
	}

	keys := newTestAgentKeys(t)
	// A different Ed25519 keypair signs the response — verification against
	// the agent's public key must fail.
	wrongKeys := testAgentKeys{ed: newTestAgentKeys(t).ed, mldsa: keys.mldsa}

	mlkemCiphertext, agentX25519Pub, _, err := wscrypto.AgentHandshake(
		hubKeys.MLKEMEncapKey,
		hubKeys.X25519PublicKey,
		agentID,
	)
	if err != nil {
		t.Fatalf("AgentHandshake failed: %v", err)
	}
	init := &messages.KeyExchangeInit{MlkemEncapsulationKey: hubKeys.MLKEMEncapKey, X25519PublicKey: hubKeys.X25519PublicKey}
	sig, mldsaSig := signHandshakeResponse(t, wrongKeys, init, mlkemCiphertext, agentX25519Pub, agentID)

	conn := &MockConn{
		messages: [][]byte{marshalHandshakeResponse(t, mlkemCiphertext, agentX25519Pub, sig, mldsaSig)},
	}

	session, err := performHandshake(conn, agentID, keys.edPublic(t), keys.mldsa.PublicKey(), &log)
	if err == nil {
		t.Fatal("expected error for invalid agent signature")
	}
	if session != nil {
		t.Error("expected nil session on error")
	}
	if !strings.Contains(err.Error(), "agent signature") {
		t.Errorf("expected error mentioning agent signature, got: %v", err)
	}
}

func TestPerformHandshake_MissingAgentSignature(t *testing.T) {
	setupHandlerTestEnv(t)
	log := testLogger()

	agentID := "test-agent-id"
	hubKeys, err := wscrypto.GenerateHubKeys()
	if err != nil {
		t.Fatalf("failed to generate hub keys: %v", err)
	}

	agentSigningPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	mlkemCiphertext, agentX25519Pub, _, err := wscrypto.AgentHandshake(
		hubKeys.MLKEMEncapKey,
		hubKeys.X25519PublicKey,
		agentID,
	)
	if err != nil {
		t.Fatalf("AgentHandshake failed: %v", err)
	}

	// No AgentSignature set at all.
	resp := &messages.ClientMessage{
		Payload: &messages.ClientMessage_KeyExchangeResponse{
			KeyExchangeResponse: &messages.KeyExchangeResponse{
				MlkemCiphertext:      mlkemCiphertext,
				AgentX25519PublicKey: agentX25519Pub,
			},
		},
	}
	respData, err := proto.Marshal(resp)
	if err != nil {
		t.Fatalf("failed to marshal response: %v", err)
	}

	conn := &MockConn{
		messages: [][]byte{respData},
	}

	session, err := performHandshake(conn, agentID, agentSigningPub, nil, &log)
	if err == nil {
		t.Fatal("expected error for missing agent signature")
	}
	if session != nil {
		t.Error("expected nil session on error")
	}
}

func TestHub_SendStatusDistinguishesOfflineAndBufferFull(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)
	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{Ping: &messages.PingRequest{Timestamp: 1}},
	}

	sent, offline, unsupported := h.SendStatus("missing-agent", msg, "")
	if sent || !offline || unsupported {
		t.Fatalf("SendStatus(offline) = (%v, %v, %v), want (false, true, false)", sent, offline, unsupported)
	}

	client := &Client{
		Id:   "agent-buf",
		Send: make(chan *messages.ServerMessage, 1),
	}
	h.mu.Lock()
	h.clients[client.Id] = client
	h.mu.Unlock()

	sent, offline, unsupported = h.SendStatus(client.Id, msg, "deployment-files")
	if sent || offline || !unsupported {
		t.Fatalf("SendStatus(unsupported) = (%v, %v, %v), want (false, false, true)", sent, offline, unsupported)
	}

	sent, offline, unsupported = h.SendStatus(client.Id, msg, "")
	if !sent || offline || unsupported {
		t.Fatalf("SendStatus(first) = (%v, %v, %v), want (true, false, false)", sent, offline, unsupported)
	}

	sent, offline, unsupported = h.SendStatus(client.Id, msg, "")
	if sent || offline || unsupported {
		t.Fatalf("SendStatus(buffer full) = (%v, %v, %v), want (false, false, false)", sent, offline, unsupported)
	}
}

func TestHandleClientMessage_DeployResultNotifiesOnlyWhenTracked(t *testing.T) {
	setupDeployTestEnv(t)
	log := testLogger()
	h := NewHub(&log)

	var notified []string
	h.SetOnDeployComplete(func(agentID, applicationID string) {
		notified = append(notified, agentID+":"+applicationID)
	})

	app := seedDeployApp(t, models.Syncing)
	hubSession, err := wscrypto.NewSession(make([]byte, 32), wscrypto.RoleHub)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	agentSession := newAgentTestSession(t)
	client := &Client{Id: "agent-1", hub: h, Send: make(chan *messages.ServerMessage, 4), session: hubSession}

	sendEncryptedResult := func(reqID string) {
		t.Helper()
		env, encErr := agentSession.Encrypt(&messages.ClientMessage{
			Payload: &messages.ClientMessage_DeployResult{
				DeployResult: &messages.DeployResult{
					RequestId:     reqID,
					ApplicationId: app.Id,
					Success:       true,
				},
			},
		})
		if encErr != nil {
			t.Fatalf("Encrypt: %v", encErr)
		}
		handleClientMessage(t.Context(), client, &messages.ClientMessage{
			Payload: &messages.ClientMessage_EncryptedPayload{EncryptedPayload: env},
		}, &log)
	}

	// Untracked result for an unknown request must not free catch-up slots.
	sendEncryptedResult("req-bogus")
	if len(notified) != 0 {
		t.Fatalf("expected untracked DeployResult not to call onDeployComplete, got %v", notified)
	}

	// Tracked deployment result calls onDeployComplete.
	if _, err := deployments.Start(t.Context(), &app, "services: {}\n", "req-real"); err != nil {
		t.Fatalf("start deployment: %v", err)
	}
	sendEncryptedResult("req-real")
	if len(notified) != 1 || notified[0] != "agent-1:"+app.Id {
		t.Fatalf("expected onDeployComplete for tracked deploy, got %v", notified)
	}
}
