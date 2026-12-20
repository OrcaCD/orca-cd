package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentdocker "github.com/OrcaCD/orca-cd/internal/agent/docker"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/composewarnings"
	"github.com/OrcaCD/orca-cd/internal/shared/wscrypto"
	"github.com/OrcaCD/orca-cd/internal/shared/wsreject"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog"
	"google.golang.org/protobuf/proto"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

type stubSender struct {
	err  error
	sent chan *messages.ClientMessage
}

type recordingMessageConn struct {
	deadline    time.Time
	deadlineErr error
	writeCalled bool
	closed      bool
}

func (c *recordingMessageConn) SetWriteDeadline(deadline time.Time) error {
	c.deadline = deadline
	return c.deadlineErr
}

func (c *recordingMessageConn) WriteMessage(int, []byte) error {
	c.writeCalled = true
	return nil
}

func (c *recordingMessageConn) Close() error {
	c.closed = true
	return nil
}

func (s *stubSender) SendMessage(msg *messages.ClientMessage) error {
	if s.sent != nil {
		s.sent <- msg
	}

	return s.err
}

type stubDeployer struct {
	block    chan struct{}
	err      error
	reqCh    chan agentdocker.DeployRequest
	deleteCh chan agentdocker.DeleteRequest
	warnings []composewarnings.Warning
	images   []*messages.ServiceImage
	retained sync.Map
}

func (d *stubDeployer) SetImageRetention(appID string, retention *messages.ImageRetention) {
	d.retained.Store(appID, retention)
}

func (d *stubDeployer) ServiceImages(context.Context, string) ([]*messages.ServiceImage, error) {
	return d.images, nil
}

func (d *stubDeployer) Remove(_ context.Context, req agentdocker.DeleteRequest) error {
	if d.deleteCh != nil {
		d.deleteCh <- req
	}
	return d.err
}

func (d *stubDeployer) DeployWithWarnings(ctx context.Context, req agentdocker.DeployRequest) ([]composewarnings.Warning, error) {
	if d.reqCh != nil {
		d.reqCh <- req
	}
	if d.block != nil {
		select {
		case <-d.block:
		case <-ctx.Done():
			return d.warnings, ctx.Err()
		}
	}

	return d.warnings, d.err
}

// newTestServer starts a test WebSocket server. The handler is called for each
// accepted connection. The server is closed when the test ends.
func newTestServer(t *testing.T, handler func(*websocket.Conn)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade error: %v", err)
			return
		}
		defer conn.Close() //nolint:errcheck
		handler(conn)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func dialServer(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	u := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, resp, err := websocket.DefaultDialer.Dial(u, nil)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial error: %v", err)
	}
	t.Cleanup(func() { conn.Close() }) //nolint:errcheck,gosec
	return conn
}

func marshalServer(t *testing.T, msg *messages.ServerMessage) []byte {
	t.Helper()
	data, err := proto.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}
	return data
}

func TestHandleServerMessage_Ping(t *testing.T) {
	pingts := time.Now().UnixMilli()
	pingBytes := marshalServer(t, &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{
			Ping: &messages.PingRequest{Timestamp: pingts},
		},
	})

	var receivedPong *messages.PongResponse
	done := make(chan struct{})

	srv := newTestServer(t, func(serverConn *websocket.Conn) {
		defer close(done)
		if err := serverConn.WriteMessage(websocket.BinaryMessage, pingBytes); err != nil {
			t.Errorf("write ping: %v", err)
			return
		}
		if err := serverConn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil { //nolint:errcheck
			t.Errorf("set read deadline: %v", err)
			return
		}
		_, data, err := serverConn.ReadMessage()
		if err != nil {
			t.Errorf("read pong: %v", err)
			return
		}
		resp := &messages.ClientMessage{}
		if err := proto.Unmarshal(data, resp); err != nil {
			t.Errorf("unmarshal pong: %v", err)
			return
		}
		pong, ok := resp.Payload.(*messages.ClientMessage_Pong)
		if !ok {
			t.Errorf("expected Pong payload, got %T", resp.Payload)
			return
		}
		receivedPong = pong.Pong
	})

	clientConn := dialServer(t, srv)
	defer clientConn.Close() //nolint:errcheck

	if err := clientConn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	_, data, err := clientConn.ReadMessage()
	if err != nil {
		t.Fatalf("client read ping: %v", err)
	}
	msg := &messages.ServerMessage{}
	if err := proto.Unmarshal(data, msg); err != nil {
		t.Fatalf("unmarshal ping: %v", err)
	}
	sender := newMessageSender(clientConn, nil)
	handleServerMessage(context.Background(), msg, nil, sender, nil, nil, newStreamManager())

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for server to receive pong")
	}

	if receivedPong == nil {
		t.Fatal("never received a Pong")
	}
	if receivedPong.Timestamp < pingts {
		t.Errorf("pong timestamp %d is before ping timestamp %d", receivedPong.Timestamp, pingts)
	}
}

func TestHandleServerMessage_UnknownPayload(t *testing.T) {
	writeReceived := make(chan struct{}, 1)

	srv := newTestServer(t, func(serverConn *websocket.Conn) {
		if err := serverConn.SetReadDeadline(time.Now().Add(300 * time.Millisecond)); err != nil {
			t.Errorf("set read deadline: %v", err)
			return
		}
		if _, _, err := serverConn.ReadMessage(); err == nil {
			writeReceived <- struct{}{}
		}
	})

	clientConn := dialServer(t, srv)
	defer clientConn.Close() //nolint:errcheck

	sender := newMessageSender(clientConn, nil)
	handleServerMessage(context.Background(), &messages.ServerMessage{}, nil, sender, nil, nil, newStreamManager())

	select {
	case <-writeReceived:
		t.Error("expected no response for unknown message, but server received one")
	case <-time.After(400 * time.Millisecond):
	}
}

func TestReadHubMessage_TimesOutWhenHubIsSilent(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	srv := newTestServer(t, func(*websocket.Conn) { <-release })
	conn := dialServer(t, srv)

	start := time.Now()
	_, err := readHubMessage(conn, 100*time.Millisecond)
	if err == nil {
		t.Fatal("expected a timeout error, got nil")
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected a timeout error, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("read blocked for %s despite the deadline", elapsed)
	}
}

func TestReadHubMessage_RenewsDeadlineOnEachRead(t *testing.T) {
	srv := newTestServer(t, func(c *websocket.Conn) {
		// Each message arrives within the timeout, but the total exceeds it.
		for range 3 {
			time.Sleep(100 * time.Millisecond)
			if err := c.WriteMessage(websocket.BinaryMessage, []byte("ok")); err != nil {
				return
			}
		}
	})
	conn := dialServer(t, srv)

	for i := range 3 {
		data, err := readHubMessage(conn, 250*time.Millisecond)
		if err != nil {
			t.Fatalf("read %d failed: %v", i, err)
		}
		if string(data) != "ok" {
			t.Fatalf("read %d: unexpected data %q", i, data)
		}
	}
}

func TestConnectWithRetry_Success(t *testing.T) {
	srv := newTestServer(t, func(conn *websocket.Conn) {
		time.Sleep(200 * time.Millisecond)
	})

	u := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, err := connectWithRetry(context.Background(), websocket.DefaultDialer, u, "Bearer test-token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conn == nil {
		t.Fatal("expected non-nil connection")
	}
	conn.Close() //nolint:errcheck,gosec
}

func TestConnectWithRetry_AuthHeader(t *testing.T) {
	const token = "Bearer super-secret"
	gotHeader := make(chan string, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader <- r.Header.Get("Authorization")
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close() //nolint:errcheck
		time.Sleep(200 * time.Millisecond)
	}))
	t.Cleanup(srv.Close)

	u := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, err := connectWithRetry(context.Background(), websocket.DefaultDialer, u, token)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	conn.Close() //nolint:errcheck,gosec

	select {
	case h := <-gotHeader:
		if h != token {
			t.Errorf("expected Authorization %q, got %q", token, h)
		}
	case <-time.After(time.Second):
		t.Error("server never received a request")
	}
}

func newTLSWebSocketServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close() //nolint:errcheck
		time.Sleep(200 * time.Millisecond)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestNewDialer_RejectsUntrustedCertificate(t *testing.T) {
	srv := newTLSWebSocketServer(t)

	u := "wss" + strings.TrimPrefix(srv.URL, "https")
	conn, resp, err := newDialer(nil).Dial(u, nil)
	if resp != nil {
		resp.Body.Close() //nolint:errcheck,gosec
	}
	if err == nil {
		conn.Close() //nolint:errcheck,gosec
		t.Fatal("expected certificate verification error, got nil")
	}
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); !ok {
		t.Errorf("expected x509.UnknownAuthorityError, got %T: %v", err, err)
	}
}

func TestConnectWithRetry_CustomCA(t *testing.T) {
	srv := newTLSWebSocketServer(t)

	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())

	u := "wss" + strings.TrimPrefix(srv.URL, "https")
	conn, err := connectWithRetry(context.Background(), newDialer(pool), u, "Bearer test-token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	conn.Close() //nolint:errcheck,gosec
}

func TestConnectWithRetry_RetriesBeforeSuccess(t *testing.T) {
	const wantAttempts = 3
	var attempt atomic.Int32

	// The handler is an HTTP handler (not a WebSocket handler) so that we can
	// reject the upgrade request with a 503 on early attempts. This causes
	// websocket.DefaultDialer.Dial to return an error, which is the condition
	// connectWithRetry retries on.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempt.Add(1)
		if n < wantAttempts {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade error: %v", err)
			return
		}
		defer conn.Close() //nolint:errcheck
		time.Sleep(200 * time.Millisecond)
	}))
	t.Cleanup(srv.Close)

	u := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, err := connectWithRetry(context.Background(), websocket.DefaultDialer, u, "Bearer test-token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conn == nil {
		t.Fatal("expected non-nil connection after retries")
	}
	conn.Close() //nolint:errcheck,gosec

	if got := attempt.Load(); got < wantAttempts {
		t.Errorf("expected at least %d attempts, got %d", wantAttempts, got)
	}
}

func TestConnectWithRetry_LogsRejectionReason(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		reason     string
		wantInLog  string
		wantStatus string
	}{
		{"ip not allowed", http.StatusForbidden, wsreject.IPNotAllowed, "not in its allowed IPs list", `"status":403`},
		{"already connected", http.StatusConflict, wsreject.AlreadyConnected, "already connected", `"status":409`},
		{"forbidden without reason", http.StatusForbidden, "", "proxy in front of the hub", `"status":403`},
		{"unknown reason", http.StatusForbidden, "something_new", "proxy in front of the hub", `"status":403`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var attempt atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if attempt.Add(1) == 1 {
					if tt.reason != "" {
						w.Header().Set(wsreject.Header, tt.reason)
					}
					w.WriteHeader(tt.status)
					return
				}
				conn, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					t.Errorf("upgrade error: %v", err)
					return
				}
				defer conn.Close() //nolint:errcheck
				time.Sleep(200 * time.Millisecond)
			}))
			t.Cleanup(srv.Close)

			var buf bytes.Buffer
			origLog := Log
			Log = zerolog.New(&buf)
			t.Cleanup(func() { Log = origLog })

			u := "ws" + strings.TrimPrefix(srv.URL, "http")
			conn, err := connectWithRetry(context.Background(), websocket.DefaultDialer, u, "Bearer test-token")
			if err != nil {
				t.Fatalf("expected retry to succeed, got error: %v", err)
			}
			conn.Close() //nolint:errcheck,gosec

			out := buf.String()
			if !strings.Contains(out, tt.wantInLog) {
				t.Errorf("expected log to contain %q, got: %s", tt.wantInLog, out)
			}
			if !strings.Contains(out, tt.wantStatus) {
				t.Errorf("expected log to contain %q, got: %s", tt.wantStatus, out)
			}
		})
	}
}

func TestConnectWithRetry_ContextCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	done := make(chan struct{})
	go func() {
		defer close(done)
		u := "ws" + strings.TrimPrefix(srv.URL, "http")
		conn, err := connectWithRetry(ctx, websocket.DefaultDialer, u, "Bearer test-token")
		if err == nil {
			conn.Close() //nolint:errcheck,gosec
			t.Errorf("expected error on context cancellation, got nil")
		}
	}()

	time.Sleep(200 * time.Millisecond)
	cancel()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("connectWithRetry did not return after context cancellation")
	}
}

func TestConnectWithRetry_PreCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cancel()

	conn, err := connectWithRetry(ctx, websocket.DefaultDialer, "ws://localhost:1", "Bearer test-token")
	if err == nil {
		conn.Close() //nolint:errcheck,gosec
		t.Fatal("expected error for pre-cancelled context, got nil")
	}
	if conn != nil {
		t.Errorf("expected nil conn, got non-nil")
	}
}

// signHandshakeInit signs the hub's KeyExchangeInit payload for testing.
func signHandshakeInit(t *testing.T, priv ed25519.PrivateKey, mlkemKey, x25519Key []byte, agentID string) []byte {
	t.Helper()
	return ed25519.Sign(priv, wscrypto.HandshakeSignaturePayload(mlkemKey, x25519Key, agentID))
}

func signMLDSA(t *testing.T, key *mldsa.PrivateKey, payload []byte) []byte {
	t.Helper()
	sig, err := key.Sign(nil, payload, nil)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	return sig
}

func newTestMLDSAKey(t *testing.T) *mldsa.PrivateKey {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	return key
}

func handshakeTestConfig(agentID string, hubPub ed25519.PublicKey, hubMLDSAKey *mldsa.PrivateKey, agentKey ed25519.PrivateKey, agentMLDSAKey *mldsa.PrivateKey) Config {
	keyHash := sha256.Sum256(hubMLDSAKey.PublicKey().Bytes())
	return Config{
		AgentID:                agentID,
		HubPublicKey:           hubPub,
		HubMLDSAPublicKeyHash:  keyHash[:],
		SigningPrivateKey:      agentKey,
		MLDSASigningPrivateKey: agentMLDSAKey,
	}
}

func TestPerformHandshake_Success(t *testing.T) {
	hubKeys, err := wscrypto.GenerateHubKeys()
	if err != nil {
		t.Fatalf("GenerateHubKeys: %v", err)
	}
	hubPub, hubPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	agentSigningPub, agentSigningPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	hubMLDSAKey := newTestMLDSAKey(t)
	agentMLDSAKey := newTestMLDSAKey(t)

	const agentID = "agent-1"
	sig := signHandshakeInit(t, hubPriv, hubKeys.MLKEMEncapKey, hubKeys.X25519PublicKey, agentID)
	mldsaSig := signMLDSA(t, hubMLDSAKey, wscrypto.HandshakeSignaturePayload(hubKeys.MLKEMEncapKey, hubKeys.X25519PublicKey, agentID))

	srv := newTestServer(t, func(serverConn *websocket.Conn) {
		init := &messages.ServerMessage{
			Payload: &messages.ServerMessage_KeyExchangeInit{
				KeyExchangeInit: &messages.KeyExchangeInit{
					MlkemEncapsulationKey: hubKeys.MLKEMEncapKey,
					X25519PublicKey:       hubKeys.X25519PublicKey,
					HubSignature:          sig,
					HubMldsaSignature:     mldsaSig,
					HubMldsaPublicKey:     hubMLDSAKey.PublicKey().Bytes(),
				},
			},
		}
		data, _ := proto.Marshal(init)
		if err := serverConn.WriteMessage(websocket.BinaryMessage, data); err != nil {
			t.Errorf("write init: %v", err)
			return
		}
		serverConn.SetReadDeadline(time.Now().Add(2 * time.Second)) //nolint:errcheck,gosec
		_, respData, err := serverConn.ReadMessage()
		if err != nil {
			t.Errorf("read response: %v", err)
			return
		}
		clientMsg := &messages.ClientMessage{}
		if err := proto.Unmarshal(respData, clientMsg); err != nil {
			t.Errorf("unmarshal response: %v", err)
			return
		}
		resp := clientMsg.GetKeyExchangeResponse()
		if resp == nil {
			t.Error("expected KeyExchangeResponse")
			return
		}
		payload := wscrypto.AgentResponseSignaturePayload(hubKeys.MLKEMEncapKey, hubKeys.X25519PublicKey, resp.MlkemCiphertext, resp.AgentX25519PublicKey, agentID)
		if !ed25519.Verify(agentSigningPub, payload, resp.AgentSignature) {
			t.Error("KeyExchangeResponse signature does not verify against agent's public key")
		}
		if err := mldsa.Verify(agentMLDSAKey.PublicKey(), payload, resp.AgentMldsaSignature, nil); err != nil {
			t.Errorf("KeyExchangeResponse ML-DSA signature does not verify against agent's public key: %v", err)
		}
	})

	conn := dialServer(t, srv)
	session, err := performHandshake(conn, handshakeTestConfig(agentID, hubPub, hubMLDSAKey, agentSigningPriv, agentMLDSAKey))
	if err != nil {
		t.Fatalf("performHandshake: %v", err)
	}
	if session == nil {
		t.Fatal("expected non-nil session")
	}
}

func TestPerformHandshake_InvalidSignature(t *testing.T) {
	hubKeys, err := wscrypto.GenerateHubKeys()
	if err != nil {
		t.Fatalf("GenerateHubKeys: %v", err)
	}
	hubPub, hubPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	_, agentSigningPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	// Sign with the correct key but for a different agentID — signature will not verify.
	badSig := signHandshakeInit(t, hubPriv, hubKeys.MLKEMEncapKey, hubKeys.X25519PublicKey, "different-agent")
	hubMLDSAKey := newTestMLDSAKey(t)
	mldsaSig := signMLDSA(t, hubMLDSAKey, wscrypto.HandshakeSignaturePayload(hubKeys.MLKEMEncapKey, hubKeys.X25519PublicKey, "agent-1"))

	srv := newTestServer(t, func(serverConn *websocket.Conn) {
		init := &messages.ServerMessage{
			Payload: &messages.ServerMessage_KeyExchangeInit{
				KeyExchangeInit: &messages.KeyExchangeInit{
					MlkemEncapsulationKey: hubKeys.MLKEMEncapKey,
					X25519PublicKey:       hubKeys.X25519PublicKey,
					HubSignature:          badSig,
					HubMldsaSignature:     mldsaSig,
					HubMldsaPublicKey:     hubMLDSAKey.PublicKey().Bytes(),
				},
			},
		}
		data, _ := proto.Marshal(init)
		serverConn.WriteMessage(websocket.BinaryMessage, data) //nolint:errcheck,gosec
		time.Sleep(500 * time.Millisecond)
	})

	conn := dialServer(t, srv)
	_, err = performHandshake(conn, handshakeTestConfig("agent-1", hubPub, hubMLDSAKey, agentSigningPriv, newTestMLDSAKey(t)))
	if err == nil {
		t.Fatal("expected error for invalid hub signature")
	}
}

func TestPerformHandshake_RejectsBadHubMLDSA(t *testing.T) {
	hubKeys, err := wscrypto.GenerateHubKeys()
	if err != nil {
		t.Fatalf("GenerateHubKeys: %v", err)
	}
	hubPub, hubPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	_, agentSigningPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pinnedKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	otherKey, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	const agentID = "agent-1"
	payload := wscrypto.HandshakeSignaturePayload(hubKeys.MLKEMEncapKey, hubKeys.X25519PublicKey, agentID)
	sign := func(key *mldsa.PrivateKey) []byte {
		sig, err := key.Sign(nil, payload, nil)
		if err != nil {
			t.Fatalf("Sign: %v", err)
		}
		return sig
	}

	tests := []struct {
		name      string
		publicKey []byte
		signature []byte
	}{
		{"missing signature", pinnedKey.PublicKey().Bytes(), nil},
		{"wrong signature", pinnedKey.PublicKey().Bytes(), sign(otherKey)},
		{"missing public key", nil, sign(pinnedKey)},
		{"unpinned public key", otherKey.PublicKey().Bytes(), sign(otherKey)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newTestServer(t, func(serverConn *websocket.Conn) {
				data, _ := proto.Marshal(&messages.ServerMessage{
					Payload: &messages.ServerMessage_KeyExchangeInit{
						KeyExchangeInit: &messages.KeyExchangeInit{
							MlkemEncapsulationKey: hubKeys.MLKEMEncapKey,
							X25519PublicKey:       hubKeys.X25519PublicKey,
							HubSignature:          ed25519.Sign(hubPriv, payload),
							HubMldsaSignature:     tt.signature,
							HubMldsaPublicKey:     tt.publicKey,
						},
					},
				})
				serverConn.WriteMessage(websocket.BinaryMessage, data) //nolint:errcheck,gosec
				time.Sleep(500 * time.Millisecond)
			})

			conn := dialServer(t, srv)
			session, err := performHandshake(conn, handshakeTestConfig(agentID, hubPub, pinnedKey, agentSigningPriv, newTestMLDSAKey(t)))
			if err == nil {
				t.Fatal("expected error for bad hub ML-DSA data")
			}
			if session != nil {
				t.Error("expected nil session on error")
			}
		})
	}
}

func TestPerformHandshake_WrongMessageType(t *testing.T) {
	srv := newTestServer(t, func(serverConn *websocket.Conn) {
		// Send a Ping instead of KeyExchangeInit.
		msg := &messages.ServerMessage{
			Payload: &messages.ServerMessage_Ping{Ping: &messages.PingRequest{Timestamp: 1}},
		}
		data, _ := proto.Marshal(msg)
		if err := serverConn.WriteMessage(websocket.BinaryMessage, data); err != nil {
			t.Errorf("write: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
	})

	conn := dialServer(t, srv)
	_, err := performHandshake(conn, Config{AgentID: "agent-1"})
	if err == nil {
		t.Fatal("expected error when server sends wrong message type")
	}
}

func TestPerformHandshake_InvalidProtoData(t *testing.T) {
	srv := newTestServer(t, func(serverConn *websocket.Conn) {
		// Send bytes that are not valid protobuf.
		if err := serverConn.WriteMessage(websocket.BinaryMessage, []byte{0xFF, 0xFF, 0xFF}); err != nil {
			t.Errorf("write: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
	})

	conn := dialServer(t, srv)
	_, err := performHandshake(conn, Config{AgentID: "agent-1"})
	if err == nil {
		t.Fatal("expected error for invalid protobuf data")
	}
}

func TestSendMessage_AllowedUnencrypted(t *testing.T) {
	var received *messages.ClientMessage
	done := make(chan struct{})

	srv := newTestServer(t, func(serverConn *websocket.Conn) {
		defer close(done)
		serverConn.SetReadDeadline(time.Now().Add(2 * time.Second)) //nolint:errcheck,gosec
		_, data, err := serverConn.ReadMessage()
		if err != nil {
			t.Errorf("read: %v", err)
			return
		}
		msg := &messages.ClientMessage{}
		if err := proto.Unmarshal(data, msg); err != nil {
			t.Errorf("unmarshal: %v", err)
			return
		}
		received = msg
	})

	conn := dialServer(t, srv)
	pong := &messages.ClientMessage{
		Payload: &messages.ClientMessage_Pong{Pong: &messages.PongResponse{Timestamp: 42}},
	}
	sender := newMessageSender(conn, nil)
	if err := sender.SendMessage(pong); err != nil {
		t.Fatalf("Send: %v", err)
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for server to receive message")
	}

	if received == nil || received.GetPong() == nil {
		t.Fatal("expected pong message to arrive unencrypted")
	}
	if received.GetPong().Timestamp != 42 {
		t.Errorf("expected timestamp 42, got %d", received.GetPong().Timestamp)
	}
}

func newHubTestSession(t *testing.T) *wscrypto.Session {
	t.Helper()
	session, err := wscrypto.NewSession(make([]byte, 32), wscrypto.RoleHub)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	return session
}

func TestSendMessage_Encrypted(t *testing.T) {
	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleAgent)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	var received *messages.ClientMessage
	done := make(chan struct{})

	srv := newTestServer(t, func(serverConn *websocket.Conn) {
		defer close(done)
		serverConn.SetReadDeadline(time.Now().Add(2 * time.Second)) //nolint:errcheck,gosec
		_, data, err := serverConn.ReadMessage()
		if err != nil {
			t.Errorf("read: %v", err)
			return
		}
		msg := &messages.ClientMessage{}
		if err := proto.Unmarshal(data, msg); err != nil {
			t.Errorf("unmarshal: %v", err)
			return
		}
		received = msg
	})

	conn := dialServer(t, srv)
	// KeyExchangeResponse is not allowed unencrypted — Send must encrypt it.
	innerMsg := &messages.ClientMessage{
		Payload: &messages.ClientMessage_KeyExchangeResponse{
			KeyExchangeResponse: &messages.KeyExchangeResponse{},
		},
	}
	sender := newMessageSender(conn, session)
	if err := sender.SendMessage(innerMsg); err != nil {
		t.Fatalf("Send: %v", err)
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for server to receive message")
	}

	if received == nil || received.GetEncryptedPayload() == nil {
		t.Fatal("expected encrypted payload on the wire")
	}
}

func TestSendMessage_SetsWriteDeadline(t *testing.T) {
	conn := &recordingMessageConn{}
	sender := &messageSender{conn: conn}
	before := time.Now()

	err := sender.SendMessage(&messages.ClientMessage{
		Payload: &messages.ClientMessage_Pong{Pong: &messages.PongResponse{}},
	})
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if !conn.writeCalled {
		t.Fatal("expected WriteMessage to be called")
	}
	if conn.deadline.Before(before.Add(writeWait-time.Second)) || conn.deadline.After(time.Now().Add(writeWait+time.Second)) {
		t.Errorf("write deadline %s is not approximately %s from now", conn.deadline, writeWait)
	}
}

func TestSendMessage_DeadlineErrorClosesConnection(t *testing.T) {
	deadlineErr := errors.New("deadline failed")
	conn := &recordingMessageConn{deadlineErr: deadlineErr}
	sender := &messageSender{conn: conn}

	err := sender.SendMessage(&messages.ClientMessage{
		Payload: &messages.ClientMessage_Pong{Pong: &messages.PongResponse{}},
	})
	if !errors.Is(err, deadlineErr) {
		t.Fatalf("SendMessage error = %v, want %v", err, deadlineErr)
	}
	if conn.writeCalled {
		t.Fatal("WriteMessage was called after SetWriteDeadline failed")
	}
	if !conn.closed {
		t.Fatal("connection was not closed after SetWriteDeadline failed")
	}
}

func TestHandleServerMessage_EncryptedPing(t *testing.T) {
	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleAgent)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	var receivedPong *messages.ClientMessage
	done := make(chan struct{})

	srv := newTestServer(t, func(serverConn *websocket.Conn) {
		defer close(done)
		serverConn.SetReadDeadline(time.Now().Add(2 * time.Second)) //nolint:errcheck,gosec
		_, data, err := serverConn.ReadMessage()
		if err != nil {
			t.Errorf("read pong: %v", err)
			return
		}
		msg := &messages.ClientMessage{}
		if err := proto.Unmarshal(data, msg); err != nil {
			t.Errorf("unmarshal pong: %v", err)
			return
		}
		receivedPong = msg
	})

	conn := dialServer(t, srv)

	pingMsg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_Ping{Ping: &messages.PingRequest{Timestamp: time.Now().UnixMilli()}},
	}
	env, err := newHubTestSession(t).Encrypt(pingMsg)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	encryptedMsg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_EncryptedPayload{EncryptedPayload: env},
	}

	handleServerMessage(context.Background(), encryptedMsg, session, newMessageSender(conn, session), nil, nil, newStreamManager())

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for server to receive pong response")
	}

	if receivedPong == nil || receivedPong.GetPong() == nil {
		t.Fatal("expected a Pong response after handling encrypted Ping")
	}
}

func TestHandleServerMessage_DeployRequest(t *testing.T) {
	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleAgent)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}
	deployedImages := []*messages.ServiceImage{{Service: "app", ImageId: "sha256:new", PinnedRef: "ghcr.io/orcacd/billing@sha256:new"}}
	deployer := &stubDeployer{
		reqCh: make(chan agentdocker.DeployRequest, 1), images: deployedImages,
		warnings: []composewarnings.Warning{{Code: "missing_restart_policy", Service: "app"}},
	}
	const composeFile = "services:\n  app:\n    image: ghcr.io/orcacd/billing:1.0.0\n"

	deployMsg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_DeployRequest{
			DeployRequest: &messages.DeployRequest{
				RequestId:       "req-1",
				ApplicationId:   "app-1",
				ApplicationName: "billing",
				ComposeFile:     composeFile,
				DeleteOldImages: true,
				PinnedImages: []*messages.ServiceImage{
					{Service: "app", ImageId: "sha256:old", PinnedRef: "ghcr.io/orcacd/billing@sha256:old"},
					{Service: "worker", ImageId: "sha256:worker"},
				},
				ImageRetention: &messages.ImageRetention{KeepImageIds: []string{"sha256:old"}},
			},
		},
	}
	env, err := newHubTestSession(t).Encrypt(deployMsg)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	handleServerMessage(context.Background(), &messages.ServerMessage{
		Payload: &messages.ServerMessage_EncryptedPayload{
			EncryptedPayload: env,
		},
	}, session, sender, deployer, nil, newStreamManager())

	select {
	case req := <-deployer.reqCh:
		if req.ApplicationID != "app-1" {
			t.Fatalf("expected application id %q, got %q", "app-1", req.ApplicationID)
		}
		if req.ApplicationName != "billing" {
			t.Fatalf("expected application name %q, got %q", "billing", req.ApplicationName)
		}
		if !req.DeleteOldImages {
			t.Fatal("expected DeleteOldImages=true to be passed through from the request")
		}
		if retained, _ := deployer.retained.Load("app-1"); retained == nil || retained.(*messages.ImageRetention).KeepImageIds[0] != "sha256:old" {
			t.Fatalf("expected the image retention to be stored before deploying, got %v", retained)
		}
		wantPins := map[string]string{"app": "ghcr.io/orcacd/billing@sha256:old", "worker": "sha256:worker"}
		if !maps.Equal(req.PinnedImages, wantPins) {
			t.Fatalf("expected pinned images %v, got %v", wantPins, req.PinnedImages)
		}
		wantIDs := map[string]string{"app": "sha256:old", "worker": "sha256:worker"}
		if !maps.Equal(req.PinnedImageIDs, wantIDs) {
			t.Fatalf("expected local image IDs %v, got %v", wantIDs, req.PinnedImageIDs)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for deploy request")
	}

	select {
	case msg := <-sender.sent:
		result := msg.GetDeployResult()
		if result == nil {
			t.Fatal("expected deploy result payload")
		}
		if !result.Success {
			t.Fatal("expected successful deploy result")
		}
		if result.RequestId != "req-1" {
			t.Fatalf("expected request id %q, got %q", "req-1", result.RequestId)
		}
		if len(result.Images) != 1 || result.Images[0].ImageId != "sha256:new" {
			t.Fatalf("expected the deployed images in the result, got %v", result.Images)
		}
		if result.ComposeFileSha256 != composewarnings.Hash(composeFile) {
			t.Fatalf("unexpected compose file hash: %q", result.ComposeFileSha256)
		}
		if len(result.Warnings) != 1 || result.Warnings[0].Code != "missing_restart_policy" {
			t.Fatalf("unexpected warnings: %#v", result.Warnings)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for deploy result")
	}
}

func TestHandleServerMessage_EncryptedDecryptError(t *testing.T) {
	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleAgent)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	// Invalid ciphertext — AEGIS authentication will fail.
	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_EncryptedPayload{
			EncryptedPayload: &messages.EncryptedPayload{
				Nonce:      make([]byte, 32),
				Ciphertext: []byte{0x01, 0x02},
			},
		},
	}
	handleServerMessage(context.Background(), msg, session, &stubSender{}, nil, nil, newStreamManager()) // must return without panic
}

func TestHandleServerMessage_DoublyEncrypted(t *testing.T) {
	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleAgent)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	// Inner payload is itself an EncryptedPayload — should be dropped after one unwrap.
	innerMsg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_EncryptedPayload{
			EncryptedPayload: &messages.EncryptedPayload{Nonce: make([]byte, 32), Ciphertext: []byte{0x01}},
		},
	}
	env, err := newHubTestSession(t).Encrypt(innerMsg)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_EncryptedPayload{EncryptedPayload: env},
	}
	handleServerMessage(context.Background(), msg, session, &stubSender{}, nil, nil, newStreamManager()) // must drop without panic
}

func TestHandleServerMessage_DropsUnencryptedNonPing(t *testing.T) {
	// KeyExchangeInit is not a Ping and not wrapped in EncryptedPayload — must be dropped.
	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_KeyExchangeInit{KeyExchangeInit: &messages.KeyExchangeInit{}},
	}
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}
	handleServerMessage(context.Background(), msg, nil, sender, nil, nil, newStreamManager())
	if len(sender.sent) != 0 {
		t.Errorf("expected unencrypted non-ping message to be dropped, got %d outgoing messages", len(sender.sent))
	}
}

type stubPoller struct {
	mu             sync.Mutex
	snapshots      [][]agentdocker.AppPollConfig
	triggeredAppID string
	triggeredReqID string
	triggeredDel   bool
	applyCh        chan struct{}
	triggerCh      chan struct{}
	checkedAppID   string
	checkedPolicy  agentdocker.ReleaseAgePolicy
	triggeredPol   agentdocker.ReleaseAgePolicy
	checkCh        chan struct{}
}

func (p *stubPoller) ApplySettings(apps []agentdocker.AppPollConfig) {
	p.mu.Lock()
	cp := append([]agentdocker.AppPollConfig(nil), apps...)
	p.snapshots = append(p.snapshots, cp)
	p.mu.Unlock()
	if p.applyCh != nil {
		p.applyCh <- struct{}{}
	}
}

func (p *stubPoller) TriggerNow(appID, appName, requestID string, deleteOld bool, policy agentdocker.ReleaseAgePolicy) {
	p.triggeredAppID = appID
	p.triggeredPol = policy
	p.triggeredReqID = requestID
	p.triggeredDel = deleteOld
	if p.triggerCh != nil {
		p.triggerCh <- struct{}{}
	}
}

func (p *stubPoller) CheckNow(appID, _ string, policy agentdocker.ReleaseAgePolicy) {
	p.checkedAppID = appID
	p.checkedPolicy = policy
	if p.checkCh != nil {
		p.checkCh <- struct{}{}
	}
}

func (p *stubPoller) lastSnapshot() []agentdocker.AppPollConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.snapshots) == 0 {
		return nil
	}
	return p.snapshots[len(p.snapshots)-1]
}

func TestHandleServerMessage_AgentSettings(t *testing.T) {
	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleAgent)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	poller := &stubPoller{applyCh: make(chan struct{}, 1)}

	settingsMsg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_AgentSettings{
			AgentSettings: &messages.AgentSettings{
				ImagePollSettings: []*messages.ImagePollSettings{
					{
						ApplicationId:   "app-1",
						ApplicationName: "myapp",
						Enabled:         true,
						IntervalSeconds: 120,
						DeleteOldImages: true,
					},
					{
						ApplicationId:   "app-2",
						ApplicationName: "billing",
						Enabled:         false,
					},
				},
			},
		},
	}
	env, err := newHubTestSession(t).Encrypt(settingsMsg)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	handleServerMessage(context.Background(), &messages.ServerMessage{
		Payload: &messages.ServerMessage_EncryptedPayload{EncryptedPayload: env},
	}, session, &stubSender{}, nil, poller, newStreamManager())

	select {
	case <-poller.applyCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ApplySettings call")
	}

	snap := poller.lastSnapshot()
	if len(snap) != 2 {
		t.Fatalf("expected snapshot with 2 entries, got %d", len(snap))
	}

	// Find entries by appID rather than assuming order.
	byID := make(map[string]agentdocker.AppPollConfig, 2)
	for _, entry := range snap {
		byID[entry.AppID] = entry
	}

	u1, ok := byID["app-1"]
	if !ok {
		t.Fatal("missing entry for app-1")
	}
	if u1.AppName != "myapp" {
		t.Errorf("app-1: expected AppName %q, got %q", "myapp", u1.AppName)
	}
	if !u1.Settings.Enabled {
		t.Error("app-1: expected Enabled=true")
	}
	if u1.Settings.IntervalSeconds != 120 {
		t.Errorf("app-1: expected interval 120, got %d", u1.Settings.IntervalSeconds)
	}
	if !u1.Settings.DeleteOldImages {
		t.Error("app-1: expected DeleteOldImages=true")
	}

	u2, ok := byID["app-2"]
	if !ok {
		t.Fatal("missing entry for app-2")
	}
	if u2.AppName != "billing" {
		t.Errorf("app-2: expected AppName %q, got %q", "billing", u2.AppName)
	}
	if u2.Settings.Enabled {
		t.Error("app-2: expected Enabled=false")
	}
}

func TestHandleServerMessage_PullImagesRequest(t *testing.T) {
	sessionKey := make([]byte, 32)
	session, err := wscrypto.NewSession(sessionKey, wscrypto.RoleAgent)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	poller := &stubPoller{triggerCh: make(chan struct{}, 1)}

	pullMsg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_PullImagesRequest{
			PullImagesRequest: &messages.PullImagesRequest{
				RequestId:       "req-42",
				ApplicationId:   "app-2",
				ApplicationName: "billing",
				DeleteOldImages: true,
				ReleaseAge:      &messages.ReleaseAgePolicy{AutoUpdateDisabledServices: []string{"db"}},
				Services:        []string{"db"},
			},
		},
	}
	env, err := newHubTestSession(t).Encrypt(pullMsg)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	handleServerMessage(context.Background(), &messages.ServerMessage{
		Payload: &messages.ServerMessage_EncryptedPayload{EncryptedPayload: env},
	}, session, &stubSender{}, nil, poller, newStreamManager())

	select {
	case <-poller.triggerCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for TriggerNow call")
	}

	if poller.triggeredAppID != "app-2" {
		t.Errorf("expected appID %q, got %q", "app-2", poller.triggeredAppID)
	}
	if poller.triggeredReqID != "req-42" {
		t.Errorf("expected requestID %q, got %q", "req-42", poller.triggeredReqID)
	}
	if !poller.triggeredDel {
		t.Error("expected deleteOld=true to be passed through from the request")
	}
	if got := poller.triggeredPol; !slices.Equal(got.Services, []string{"db"}) || !slices.Equal(got.AutoUpdateDisabledServices, []string{"db"}) {
		t.Errorf("expected the services of the request to be passed through, got %+v", got)
	}
}

func TestHandleServerMessage_ImageCheckRequest(t *testing.T) {
	session, err := wscrypto.NewSession(make([]byte, 32), wscrypto.RoleAgent)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}

	poller := &stubPoller{checkCh: make(chan struct{}, 1), triggerCh: make(chan struct{}, 1)}
	env, err := newHubTestSession(t).Encrypt(&messages.ServerMessage{
		Payload: &messages.ServerMessage_ImageCheckRequest{
			ImageCheckRequest: &messages.ImageCheckRequest{
				ApplicationId:   "app-2",
				ApplicationName: "billing",
				ReleaseAge:      &messages.ReleaseAgePolicy{MinimumSeconds: 3600},
			},
		},
	})
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	handleServerMessage(context.Background(), &messages.ServerMessage{
		Payload: &messages.ServerMessage_EncryptedPayload{EncryptedPayload: env},
	}, session, &stubSender{}, nil, poller, newStreamManager())

	select {
	case <-poller.checkCh:
	case <-poller.triggerCh:
		t.Fatal("an image check must not pull the images")
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for CheckNow call")
	}
	if poller.checkedAppID != "app-2" {
		t.Errorf("expected appID %q, got %q", "app-2", poller.checkedAppID)
	}
	if poller.checkedPolicy.MinimumAge != time.Hour {
		t.Errorf("expected the release age of the request, got %+v", poller.checkedPolicy)
	}
}

func TestApplyAgentSettings_NilPoller(t *testing.T) {
	// Must not panic when poller is nil.
	applyAgentSettings(nil, &messages.AgentSettings{
		ImagePollSettings: []*messages.ImagePollSettings{
			{ApplicationId: "app-1", ApplicationName: "myapp", Enabled: true},
		},
	})
}

func TestExecutePullImages_NilPoller(t *testing.T) {
	// Must not panic when poller is nil.
	executePullImages(nil, &messages.PullImagesRequest{
		RequestId:       "req-1",
		ApplicationId:   "app-1",
		ApplicationName: "myapp",
	})
}

func TestExecuteImageCheck_NilPoller(t *testing.T) {
	// Must not panic when poller is nil.
	executeImageCheck(nil, &messages.ImageCheckRequest{ApplicationId: "app-1", ApplicationName: "myapp"})
}

func TestExecuteDeployment_NilDeployer(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}

	req := &messages.DeployRequest{
		RequestId:       "req-1",
		ApplicationId:   "app-1",
		ApplicationName: "billing",
		ComposeFile:     "services: {}\n",
	}
	executeDeployment(context.Background(), sender, nil, req)

	select {
	case msg := <-sender.sent:
		result := msg.GetDeployResult()
		if result == nil {
			t.Fatal("expected DeployResult payload")
		}
		if result.Success {
			t.Error("expected success=false when deployer is nil")
		}
		if result.ErrorMessage == "" {
			t.Error("expected non-empty error message")
		}
		if result.ComposeFileSha256 != "" {
			t.Errorf("expected no compose hash before analysis, got %q", result.ComposeFileSha256)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for deploy result")
	}
}

func TestExecuteDeploymentOnlyHashesComposeAfterAnalysis(t *testing.T) {
	tests := []struct {
		name     string
		warnings []composewarnings.Warning
		err      error
		wantHash bool
	}{
		{
			name: "failure before analysis",
			err:  errors.New("docker daemon is not ready"),
		},
		{
			name:     "analysis found no warnings",
			warnings: []composewarnings.Warning{},
			err:      errors.New("compose up failed"),
			wantHash: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			const composeFile = "services:\n  app:\n    image: test:1\n"
			sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}
			deployer := &stubDeployer{warnings: tt.warnings, err: tt.err}
			executeDeployment(context.Background(), sender, deployer, &messages.DeployRequest{
				RequestId:       "req-1",
				ApplicationId:   "app-1",
				ApplicationName: "billing",
				ComposeFile:     composeFile,
			})

			select {
			case msg := <-sender.sent:
				result := msg.GetDeployResult()
				if result == nil {
					t.Fatal("expected deploy result payload")
				}
				if got := result.ComposeFileSha256 != ""; got != tt.wantHash {
					t.Errorf("ComposeFileSha256 present = %t, want %t (value %q)", got, tt.wantHash, result.ComposeFileSha256)
				}
				if tt.wantHash && result.ComposeFileSha256 != composewarnings.Hash(composeFile) {
					t.Errorf("ComposeFileSha256 = %q, want hash of analyzed compose file", result.ComposeFileSha256)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for deploy result")
			}
		})
	}
}

func TestExecuteDeploymentPreservesAdditionalFilesPresence(t *testing.T) {
	for _, tt := range []struct {
		name  string
		files *messages.DeploymentFiles
		want  map[string][]byte
	}{
		{name: "absent preserves files"},
		{name: "present empty clears files", files: &messages.DeploymentFiles{}, want: map[string][]byte{}},
		{
			name:  "present files replace selection",
			files: &messages.DeploymentFiles{Files: map[string][]byte{"app.conf": []byte("test")}},
			want:  map[string][]byte{"app.conf": []byte("test")},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wire, err := proto.Marshal(&messages.DeployRequest{ApplicationId: "app-1", AdditionalFiles: tt.files})
			if err != nil {
				t.Fatal(err)
			}
			var req messages.DeployRequest
			if err := proto.Unmarshal(wire, &req); err != nil {
				t.Fatal(err)
			}
			deployer := &stubDeployer{reqCh: make(chan agentdocker.DeployRequest, 1)}
			executeDeployment(t.Context(), &stubSender{}, deployer, &req)
			got := (<-deployer.reqCh).AdditionalFiles
			if (got == nil) != (tt.want == nil) || !maps.EqualFunc(got, tt.want, bytes.Equal) {
				t.Fatalf("additional files = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestExecuteDeployment_SerializesSameApplication(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 2)}
	deployer := &stubDeployer{
		reqCh: make(chan agentdocker.DeployRequest, 2),
		block: make(chan struct{}),
	}

	req := &messages.DeployRequest{
		ApplicationId:   "app-1",
		ApplicationName: "billing",
		ComposeFile:     "services: {}\n",
	}

	go executeDeployment(context.Background(), sender, deployer, &messages.DeployRequest{
		RequestId: "req-1", ApplicationId: req.ApplicationId, ApplicationName: req.ApplicationName, ComposeFile: req.ComposeFile,
	})

	select {
	case <-deployer.reqCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first deploy to start")
	}

	go executeDeployment(context.Background(), sender, deployer, &messages.DeployRequest{
		RequestId: "req-2", ApplicationId: req.ApplicationId, ApplicationName: req.ApplicationName, ComposeFile: req.ComposeFile,
	})

	select {
	case <-deployer.reqCh:
		t.Fatal("second deploy started while the first was still running for the same application")
	case <-time.After(100 * time.Millisecond):
	}

	close(deployer.block)

	select {
	case <-deployer.reqCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for second deploy to run after the first completed")
	}

	for range 2 {
		select {
		case <-sender.sent:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for deploy result")
		}
	}
}

type stubReporter struct {
	health map[string]agentdocker.HealthState
}

func (r *stubReporter) ReportApplicationStatus(_ context.Context, sender agentdocker.MessageSender, appIDs []string) {
	statuses := make([]*messages.ApplicationStatus, 0, len(appIDs))
	for _, appID := range appIDs {
		statuses = append(statuses, &messages.ApplicationStatus{
			ApplicationId: appID,
			Health:        r.health[appID].Proto(),
		})
	}
	_ = sender.SendMessage(&messages.ClientMessage{
		Payload: &messages.ClientMessage_ApplicationStatusReport{
			ApplicationStatusReport: &messages.ApplicationStatusReport{Statuses: statuses},
		},
	})
}

func TestReportApplicationStatus_SendsOneReportForAllApps(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 4)}
	reporter := &stubReporter{health: map[string]agentdocker.HealthState{
		"app-1": agentdocker.HealthHealthy,
		"app-2": agentdocker.HealthUnhealthy,
	}}
	settings := &messages.AgentSettings{ImagePollSettings: []*messages.ImagePollSettings{
		{ApplicationId: "app-1"},
		{ApplicationId: "app-2"},
	}}

	reportApplicationStatus(context.Background(), sender, reporter, settings)

	var msg *messages.ClientMessage
	select {
	case msg = <-sender.sent:
	case <-time.After(time.Second):
		t.Fatal("expected an application status report")
	}

	report := msg.GetApplicationStatusReport()
	if report == nil {
		t.Fatalf("expected ApplicationStatusReport, got %T", msg.Payload)
	}
	if len(report.Statuses) != 2 {
		t.Fatalf("expected 2 statuses, got %d", len(report.Statuses))
	}

	// Exactly one message must have been sent.
	select {
	case <-sender.sent:
		t.Fatal("expected exactly one report message")
	default:
	}

	byID := make(map[string]messages.HealthStatus, 2)
	for _, s := range report.Statuses {
		byID[s.ApplicationId] = s.Health
	}
	if byID["app-1"] != messages.HealthStatus_HEALTH_STATUS_HEALTHY {
		t.Errorf("app-1: expected healthy, got %v", byID["app-1"])
	}
	if byID["app-2"] != messages.HealthStatus_HEALTH_STATUS_UNHEALTHY {
		t.Errorf("app-2: expected unhealthy, got %v", byID["app-2"])
	}
}

func TestReportApplicationStatus_NoAppsSendsNothing(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}
	reportApplicationStatus(context.Background(), sender, &stubReporter{}, &messages.AgentSettings{})

	select {
	case <-sender.sent:
		t.Fatal("expected no message when there are no applications")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestExecuteDelete_Success(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}
	deployer := &stubDeployer{deleteCh: make(chan agentdocker.DeleteRequest, 1)}

	executeDelete(context.Background(), sender, deployer, &messages.DeleteRequest{
		RequestId:       "req-1",
		ApplicationId:   "app-1",
		ApplicationName: "billing",
	})

	select {
	case req := <-deployer.deleteCh:
		if req.ApplicationID != "app-1" || req.ApplicationName != "billing" {
			t.Fatalf("unexpected delete request: %+v", req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Remove call")
	}

	select {
	case msg := <-sender.sent:
		result := msg.GetDeleteResult()
		if result == nil {
			t.Fatal("expected DeleteResult payload")
		}
		if !result.Success {
			t.Error("expected success=true")
		}
		if result.RequestId != "req-1" {
			t.Errorf("expected request id %q, got %q", "req-1", result.RequestId)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for delete result")
	}
}

func TestExecuteDelete_NilDeployer(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}

	executeDelete(context.Background(), sender, nil, &messages.DeleteRequest{
		RequestId:     "req-1",
		ApplicationId: "app-1",
	})

	select {
	case msg := <-sender.sent:
		result := msg.GetDeleteResult()
		if result == nil {
			t.Fatal("expected DeleteResult payload")
		}
		if result.Success {
			t.Error("expected success=false when deployer is nil")
		}
		if result.ErrorMessage == "" {
			t.Error("expected non-empty error message")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for delete result")
	}
}

func TestExecuteDelete_RemoveError(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}
	deployer := &stubDeployer{err: errors.New("remove failed")}

	executeDelete(context.Background(), sender, deployer, &messages.DeleteRequest{
		RequestId:     "req-1",
		ApplicationId: "app-1",
	})

	select {
	case msg := <-sender.sent:
		result := msg.GetDeleteResult()
		if result == nil || result.Success {
			t.Fatalf("expected failed delete result, got %+v", result)
		}
		if result.ErrorMessage == "" {
			t.Error("expected non-empty error message")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for delete result")
	}
}

func TestConnTracker_CloseNilConn(t *testing.T) {
	var tracker connTracker
	tracker.close()
}

func TestConnTracker_SetAndClose(t *testing.T) {
	serverDone := make(chan struct{})
	srv := newTestServer(t, func(serverConn *websocket.Conn) {
		defer close(serverDone)
		serverConn.SetReadDeadline(time.Now().Add(2 * time.Second)) //nolint:errcheck,gosec
		_, _, _ = serverConn.ReadMessage()
	})

	clientConn := dialServer(t, srv)

	var tracker connTracker
	tracker.setAndCancelled(context.Background(), clientConn)
	tracker.close()

	select {
	case <-serverDone:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not detect connection close")
	}
}
