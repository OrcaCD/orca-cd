package websocket

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/wscrypto"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog"
	"google.golang.org/protobuf/proto"
)

func testLogger() zerolog.Logger {
	return zerolog.New(os.Stderr).Level(zerolog.Disabled)
}

func TestNewHub(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	if h == nil {
		t.Fatal("expected non-nil hub")
		return
	}
	if h.clients == nil {
		t.Fatal("expected non-nil clients map")
	}
	if len(h.clients) != 0 {
		t.Errorf("expected empty clients map, got %d entries", len(h.clients))
	}
}

func TestHub_Register(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	wsConn := newTestWSConn(t)
	defer wsConn.Close() //nolint:errcheck

	client, err := h.Register("agent-1", wsConn)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if client == nil {
		t.Fatal("expected non-nil client")
		return
	}
	if client.Id != "agent-1" {
		t.Errorf("expected client id %q, got %q", "agent-1", client.Id)
	}
	if client.Send == nil {
		t.Fatal("expected non-nil Send channel")
	}

	h.mu.RLock()
	registered, ok := h.clients["agent-1"]
	h.mu.RUnlock()
	if !ok {
		t.Fatal("expected client to be in hub clients map")
	}
	if registered != client {
		t.Error("expected registered client to be the same pointer")
	}
}

func TestHub_Register_RejectsDuplicate(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	conn1 := newTestWSConn(t)
	defer conn1.Close() //nolint:errcheck
	conn2 := newTestWSConn(t)
	defer conn2.Close() //nolint:errcheck

	_, err := h.Register("agent-1", conn1)
	if err != nil {
		t.Fatalf("expected no error on first register, got %v", err)
	}

	_, err = h.Register("agent-1", conn2)
	if err == nil {
		t.Error("expected error when registering duplicate client Id")
	}
}

func TestHub_GetClient(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	conn := newTestWSConn(t)
	defer conn.Close() //nolint:errcheck

	registered, err := h.Register("agent-1", conn)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	got, ok := h.GetClient("agent-1")
	if !ok {
		t.Fatal("expected GetClient to find registered client")
	}
	if got != registered {
		t.Error("expected GetClient to return the registered client pointer")
	}

	if _, ok := h.GetClient("missing"); ok {
		t.Error("expected GetClient to return false for unknown id")
	}
}

func TestHub_Unregister(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	conn := newTestWSConn(t)
	defer conn.Close() //nolint:errcheck

	_, err := h.Register("agent-1", conn)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	h.Unregister("agent-1")

	h.mu.RLock()
	_, ok := h.clients["agent-1"]
	h.mu.RUnlock()
	if ok {
		t.Error("expected client to be removed from hub")
	}
}

func TestHub_Unregister_Nonexistent(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	// Should not panic
	h.Unregister("does-not-exist")
}

func TestHub_DisconnectReservesRegistrationUntilCleanupFinishes(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)
	serverConn, peerConn := newWSPair(t)
	defer peerConn.Close() //nolint:errcheck

	client, err := h.Register("agent-1", serverConn)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	h.BeginDisconnect(client)

	if h.Send("agent-1", &messages.ServerMessage{}) {
		t.Error("expected closing client to reject messages")
	}
	if _, ok := h.GetClient("agent-1"); ok {
		t.Error("expected closing client to be unavailable")
	}
	if !h.IsRegistered("agent-1") {
		t.Error("expected registration to remain reserved during cleanup")
	}
	if _, err := h.Register("agent-1", nil); err == nil {
		t.Error("expected registration to stay reserved during cleanup")
	}
	if _, ok := <-client.Send; ok {
		t.Error("expected client send channel to be closed")
	}
	if err := peerConn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	if _, _, err := peerConn.ReadMessage(); err == nil {
		t.Error("expected peer connection to close immediately")
	}

	h.FinishDisconnect(client)
	if h.IsRegistered("agent-1") {
		t.Error("expected reservation to be released after cleanup")
	}
	if _, err := h.Register("agent-1", nil); err != nil {
		t.Fatalf("expected registration after cleanup to succeed: %v", err)
	}
}

func TestHub_BeginDisconnectAlwaysClosesUnregisteredClient(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)
	serverConn, peerConn := newWSPair(t)
	defer peerConn.Close() //nolint:errcheck
	client := &Client{
		Id:   "stale-agent",
		conn: serverConn,
		Send: make(chan *messages.ServerMessage),
	}

	h.BeginDisconnect(client)

	if _, ok := <-client.Send; ok {
		t.Error("expected stale client send channel to be closed")
	}
	if err := peerConn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	if _, _, err := peerConn.ReadMessage(); err == nil {
		t.Error("expected stale peer connection to close immediately")
	}
}

func TestHub_Send_ExistingClient(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	conn := newTestWSConn(t)
	defer conn.Close() //nolint:errcheck

	client, err := h.Register("agent-1", conn)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{
			Ping: &messages.PingRequest{Timestamp: 1234},
		},
	}

	ok := h.Send("agent-1", msg)
	if !ok {
		t.Fatal("expected Send to return true for existing client")
	}

	select {
	case received := <-client.Send:
		ping := received.GetPing()
		if ping == nil {
			t.Fatal("expected ping payload")
			return
		}
		if ping.Timestamp != 1234 {
			t.Errorf("expected timestamp 1234, got %d", ping.Timestamp)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for message on client channel")
	}
}

func TestHub_Send_NonexistentClient(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{
			Ping: &messages.PingRequest{Timestamp: 1},
		},
	}

	ok := h.Send("ghost", msg)
	if ok {
		t.Error("expected Send to return false for nonexistent client")
	}
}

func TestHub_Send_FullBuffer(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	conn := newTestWSConn(t)
	defer conn.Close() //nolint:errcheck

	client, err := h.Register("agent-1", conn)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{
			Ping: &messages.PingRequest{Timestamp: 1},
		},
	}

	// Fill the buffer (capacity is 64)
	for range cap(client.Send) {
		client.Send <- msg
	}

	ok := h.Send("agent-1", msg)
	if ok {
		t.Error("expected Send to return false when buffer is full")
	}
}

func TestHub_Broadcast(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	const numClients = 5
	clients := make([]*Client, numClients)
	for i := range numClients {
		conn := newTestWSConn(t)
		defer conn.Close() //nolint:errcheck
		c, err := h.Register(strings.Repeat("a", i+1), conn)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		clients[i] = c
	}

	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{
			Ping: &messages.PingRequest{Timestamp: 9999},
		},
	}

	h.Broadcast(msg)

	for i, c := range clients {
		select {
		case received := <-c.Send:
			if received.GetPing().Timestamp != 9999 {
				t.Errorf("client %d: expected timestamp 9999, got %d", i, received.GetPing().Timestamp)
			}
		case <-time.After(time.Second):
			t.Fatalf("client %d: timed out waiting for broadcast", i)
		}
	}
}

func TestHub_Broadcast_SkipsFullBuffer(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	conn := newTestWSConn(t)
	defer conn.Close() //nolint:errcheck

	client, err := h.Register("agent-full", conn)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{
			Ping: &messages.PingRequest{Timestamp: 1},
		},
	}

	// Fill the buffer
	for range cap(client.Send) {
		client.Send <- msg
	}

	// Should not block or panic
	h.Broadcast(msg)
}

func TestHub_ConcurrentAccess(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	var wg sync.WaitGroup

	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{
			Ping: &messages.PingRequest{Timestamp: 1},
		},
	}

	// Concurrent registrations
	for i := range 20 {
		wg.Go(func() {
			conn := newTestWSConn(t)
			defer conn.Close() //nolint:errcheck
			id := strings.Repeat("x", i+1)
			_, _ = h.Register(id, conn)
			h.Send(id, msg)
			h.Unregister(id)
		})
	}

	// Concurrent broadcasts
	for range 10 {
		wg.Go(func() {
			h.Broadcast(msg)
		})
	}

	wg.Wait()
}

func TestHub_WritePump(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	// Set up a real WebSocket server/client pair
	serverConn, clientConn := newWSPair(t)
	defer clientConn.Close() //nolint:errcheck

	client, err := h.Register("agent-wp", serverConn)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	go h.WritePump(client, &log)

	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{
			Ping: &messages.PingRequest{Timestamp: 42},
		},
	}

	client.Send <- msg

	// Read on the client side
	if err := clientConn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("failed to set read deadline: %v", err)
	}
	_, data, err := clientConn.ReadMessage()
	if err != nil {
		t.Fatalf("failed to read message: %v", err)
	}

	received := &messages.ServerMessage{}
	if err := proto.Unmarshal(data, received); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}
	if received.GetPing().Timestamp != 42 {
		t.Errorf("expected timestamp 42, got %d", received.GetPing().Timestamp)
	}

	// Close the send channel to stop WritePump
	client.Close()
}

func TestHub_WritePump_NoErrorWhenConnAlreadyClosed(t *testing.T) {
	var logs bytes.Buffer
	log := zerolog.New(&logs)
	h := NewHub(&log)

	serverConn, clientConn := newWSPair(t)
	defer clientConn.Close() //nolint:errcheck

	client, err := h.Register("agent-closed", serverConn)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		h.WritePump(client, &log)
	}()

	// BeginDisconnect closes the socket before the pump exits.
	h.BeginDisconnect(client)

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("WritePump did not exit")
	}
	if strings.Contains(logs.String(), "failed to close WebSocket connection") {
		t.Errorf("unexpected close error logged: %s", logs.String())
	}
}

func TestHub_WritePump_DropsMessageWithNilSession(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	serverConn, clientConn := newWSPair(t)
	defer clientConn.Close() //nolint:errcheck

	client, err := h.Register("agent-nil-session", serverConn)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	// session is intentionally nil
	go h.WritePump(client, &log)

	// KeyExchangeInit is not allowed unencrypted and session is nil — must be dropped.
	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_KeyExchangeInit{
			KeyExchangeInit: &messages.KeyExchangeInit{},
		},
	}
	client.Send <- msg
	time.Sleep(50 * time.Millisecond)

	// Close WritePump; the underlying serverConn will also be closed.
	client.Close()

	// clientConn should not have received any data message.
	if err := clientConn.SetReadDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	_, _, readErr := clientConn.ReadMessage()
	if readErr == nil {
		t.Error("expected no message (should have been dropped), but client received data")
	}
}

func TestHub_WritePump_EncryptsNonPingMessages(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	serverConn, clientConn := newWSPair(t)
	defer clientConn.Close() //nolint:errcheck

	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleHub)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	client, err := h.Register("agent-encrypted", serverConn)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	client.session = session
	go h.WritePump(client, &log)

	// KeyExchangeInit is not allowed unencrypted — WritePump must encrypt it.
	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_KeyExchangeInit{
			KeyExchangeInit: &messages.KeyExchangeInit{},
		},
	}
	client.Send <- msg

	if err := clientConn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	_, data, err := clientConn.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	received := &messages.ServerMessage{}
	if err := proto.Unmarshal(data, received); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if received.GetEncryptedPayload() == nil {
		t.Error("expected encrypted payload from WritePump")
	}

	client.Close()
}

func TestHub_SendAgentSettings_NoClient(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	apps := []models.Application{
		{Id: "app-1", ImagePollEnabled: true, ImagePollIntervalSeconds: 120},
	}
	ok := h.SendAgentSettings(t.Context(), "nonexistent-agent", apps)
	if ok {
		t.Error("expected false when agent is not connected")
	}
}

func TestHub_SendAgentSettings(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	conn := newTestWSConn(t)
	defer conn.Close() //nolint:errcheck

	client, err := h.Register("agent-1", conn)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	apps := []models.Application{
		{
			Id:                       "app-1",
			ImagePollEnabled:         true,
			ImagePollIntervalSeconds: 120,
			DeleteOldImages:          true,
		},
		{
			Id:               "app-2",
			ImagePollEnabled: false,
		},
	}

	ok := h.SendAgentSettings(t.Context(), "agent-1", apps)
	if !ok {
		t.Fatal("expected true when agent is connected")
	}

	select {
	case msg := <-client.Send:
		settings := msg.GetAgentSettings()
		if settings == nil {
			t.Fatal("expected AgentSettings payload")
		}
		if len(settings.ImagePollSettings) != 2 {
			t.Fatalf("expected 2 poll settings, got %d", len(settings.ImagePollSettings))
		}
		byID := make(map[string]*messages.ImagePollSettings)
		for _, s := range settings.ImagePollSettings {
			byID[s.ApplicationId] = s
		}
		s1, ok := byID["app-1"]
		if !ok {
			t.Fatal("expected app-1 in settings")
		}
		if !s1.Enabled {
			t.Error("expected app-1 enabled=true")
		}
		if s1.IntervalSeconds != 120 {
			t.Errorf("expected interval 120, got %d", s1.IntervalSeconds)
		}
		if !s1.DeleteOldImages {
			t.Error("expected DeleteOldImages=true for app-1")
		}
		s2, ok := byID["app-2"]
		if !ok {
			t.Fatal("expected app-2 in settings")
		}
		if s2.Enabled {
			t.Error("expected app-2 enabled=false")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for AgentSettings message")
	}
}

func TestClient_Close(t *testing.T) {
	c := &Client{
		Id:   "test",
		Send: make(chan *messages.ServerMessage, 1),
	}

	c.Close()

	// Channel should be closed – receiving should return zero value + not ok
	_, ok := <-c.Send
	if ok {
		t.Error("expected Send channel to be closed")
	}
}

func newTestWSConn(t *testing.T) *websocket.Conn {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close() //nolint:errcheck
		<-r.Context().Done()
	}))
	t.Cleanup(func() {
		server.CloseClientConnections()
		server.Close()
	})

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("failed to dial test WS server: %v", err)
	}
	return conn
}

func newWSPair(t *testing.T) (serverConn, clientConn *websocket.Conn) {
	t.Helper()

	serverReady := make(chan *websocket.Conn, 1)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("server upgrade failed: %v", err)
			return
		}
		serverReady <- conn
	}))
	t.Cleanup(server.Close)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")
	cConn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if resp != nil {
		defer resp.Body.Close() //nolint:errcheck
	}
	if err != nil {
		t.Fatalf("client dial failed: %v", err)
	}

	select {
	case sConn := <-serverReady:
		return sConn, cConn
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for server connection")
		return nil, nil
	}
}

func TestSendWithCapability(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)
	msg := &messages.ServerMessage{}
	const capability = "additional-deployment-files"
	if sent, unsupported := h.SendWithCapability("agent-1", msg, capability); sent || unsupported {
		t.Fatal("offline agent should be reported as unavailable")
	}
	conn := newTestWSConn(t)
	defer conn.Close() //nolint:errcheck
	client, err := h.Register("agent-1", conn)
	if err != nil {
		t.Fatal(err)
	}
	if sent, unsupported := h.SendWithCapability("agent-1", msg, capability); sent || !unsupported || len(client.Send) != 0 {
		t.Fatal("request was not rejected for an agent without the capability")
	}
	client.SetCapabilities([]string{capability})
	if sent, unsupported := h.SendWithCapability("agent-1", msg, capability); !sent || unsupported {
		t.Fatal("request was not accepted for a capable agent")
	}
	select {
	case got := <-client.Send:
		if got != msg {
			t.Fatal("wrong request was queued")
		}
	default:
		t.Fatal("request was not queued")
	}
}

// Polling an application with services without automatic updates would update
// them on an agent without selective image updates.
func TestHub_SendAgentSettings_PausesPollingWithoutSelectiveImageUpdates(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)
	conn := newTestWSConn(t)
	defer conn.Close() //nolint:errcheck
	client, err := h.Register("agent-1", conn)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	apps := []models.Application{
		{Id: "app-1", ImagePollEnabled: true, ImagePollIntervalSeconds: 120, AutoUpdateDisabledServices: []string{"db"}},
		{Id: "app-2", ImagePollEnabled: true, ImagePollIntervalSeconds: 120},
	}
	enabled := func() map[string]bool {
		t.Helper()
		if !h.SendAgentSettings(t.Context(), "agent-1", apps) {
			t.Fatal("expected the settings to be sent")
		}
		byID := map[string]bool{}
		for _, s := range (<-client.Send).GetAgentSettings().GetImagePollSettings() {
			byID[s.ApplicationId] = s.Enabled
		}
		return byID
	}

	if got := enabled(); got["app-1"] || !got["app-2"] {
		t.Errorf("enabled = %v, want polling of app-1 paused", got)
	}
	client.SetCapabilities([]string{CapabilitySelectiveImageUpdates})
	if got := enabled(); !got["app-1"] || !got["app-2"] {
		t.Errorf("enabled = %v, want polling of both applications", got)
	}
}
