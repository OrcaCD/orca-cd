package routes

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/middleware"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac/rbactest"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type agentLogTestHarness struct {
	hub    *websocket.Hub
	client *websocket.Client

	mu         sync.Mutex
	reject     *messages.StreamEnd
	reqs       chan *messages.AgentLogsRequest
	cancels    chan string
	keepAlives chan string
}

func withAgentLogPeer(t *testing.T, agentID string, capabilities []string) *agentLogTestHarness {
	t.Helper()
	nop := zerolog.Nop()
	hub := websocket.NewHub(&nop)
	websocket.DefaultHub = hub
	t.Cleanup(func() { websocket.DefaultHub = nil })

	client, err := hub.Register(agentID, nil)
	if err != nil {
		t.Fatalf("failed to register fake agent: %v", err)
	}
	client.SetCapabilities(capabilities)

	peer := &agentLogTestHarness{
		hub:        hub,
		client:     client,
		reqs:       make(chan *messages.AgentLogsRequest, 16),
		cancels:    make(chan string, 16),
		keepAlives: make(chan string, 16),
	}
	go func() {
		for msg := range client.Send {
			switch {
			case msg.GetAgentLogsRequest() != nil:
				req := msg.GetAgentLogsRequest()
				peer.mu.Lock()
				reject := peer.reject
				peer.mu.Unlock()
				if reject != nil {
					hub.DeliverStreamEnd(client, &messages.StreamEnd{
						RequestId:    req.RequestId,
						Reason:       reject.Reason,
						ErrorMessage: reject.ErrorMessage,
					})
					continue
				}
				hub.ResolveStreamStarted(client, &messages.StreamStarted{RequestId: req.RequestId})
				peer.reqs <- req
			case msg.GetStreamCancel() != nil:
				peer.cancels <- msg.GetStreamCancel().RequestId
			case msg.GetStreamKeepAlive() != nil:
				peer.keepAlives <- msg.GetStreamKeepAlive().RequestId
			}
		}
	}()
	t.Cleanup(client.Close)
	return peer
}

func (p *agentLogTestHarness) nextReq(t *testing.T) *messages.AgentLogsRequest {
	t.Helper()
	select {
	case req := <-p.reqs:
		return req
	case <-time.After(2 * time.Second):
		t.Fatal("agent did not receive an AgentLogsRequest")
		return nil
	}
}

func (p *agentLogTestHarness) expectCancel(t *testing.T, requestID string) {
	t.Helper()
	select {
	case got := <-p.cancels:
		if got != requestID {
			t.Fatalf("cancelled %q, want %q", got, requestID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("agent did not receive a cancel")
	}
}

func setupAgentLogsTest(t *testing.T) (models.Agent, *agentLogTestHarness) {
	t.Helper()
	setupTestDBWithAgents(t)
	if err := db.DB.AutoMigrate(&models.User{}); err != nil {
		t.Fatalf("failed to migrate user: %v", err)
	}
	if err := rbactest.Migrate(db.DB); err != nil {
		t.Fatalf("failed to migrate rbac: %v", err)
	}

	streamTestUserID = "agent-log-user-" + uuid.NewString()
	if err := gorm.G[models.User](db.DB).Create(t.Context(), &models.User{
		Id:    streamTestUserID,
		Name:  "Agent Inspector",
		Email: "inspector@example.com",
	}); err != nil {
		t.Fatalf("failed to create user: %v", err)
	}
	if err := gorm.G[models.UserRole](db.DB).Create(t.Context(), &models.UserRole{
		UserId: streamTestUserID,
		RoleId: rbac.AdminRoleID,
		Source: models.UserRoleSourceManual,
	}); err != nil {
		t.Fatalf("failed to assign role: %v", err)
	}

	original := sseKeepAliveInterval
	t.Cleanup(func() { sseKeepAliveInterval = original })
	sseKeepAliveInterval = time.Hour

	agent := createTestAgentRecord(t, "Primary Agent", "agent-key", models.AgentStatusOnline, nil)
	peer := withAgentLogPeer(t, agent.Id, []string{websocket.CapabilityContainerMonitoring, websocket.CapabilityAgentLogs})
	return agent, peer
}

func newAgentLogServer(t *testing.T, perms *rbac.Permissions) *httptest.Server {
	t.Helper()
	router := gin.New()
	router.Use(func(c *gin.Context) {
		auth.SetClaims(c, &auth.UserClaims{
			Subject:   streamTestUserID,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		})
		auth.SetUser(c, &models.User{Id: streamTestUserID, Name: "Agent Inspector", Email: "inspector@example.com"})
		rbac.Set(c, perms)
		c.Next()
	})
	router.GET("/agents/:id/logs/stream", middleware.RequirePermission(models.ResourceAgent, models.ActionInspect), AgentLogsStreamHandler)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server
}

func TestAgentLogsStream_EmitsLinesAndEnd(t *testing.T) {
	agent, peer := setupAgentLogsTest(t)
	server := newAgentLogServer(t, rbac.New([]models.RolePermission{
		grantOn(models.ResourceAgent, models.ActionInspect, agent.Id),
	}))

	resp, cancel := openStream(t, server, server.URL+"/agents/"+agent.Id+"/logs/stream?tail=250&follow=true")
	defer cancel()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d: %s", resp.StatusCode, body)
	}

	req := peer.nextReq(t)
	if req.Tail != 250 || !req.Follow {
		t.Fatalf("req = %+v", req)
	}

	peer.hub.DeliverLogs(peer.client, &messages.ContainerLogsChunk{
		RequestId: req.RequestId,
		Lines: []*messages.LogLine{
			logLine("agent started", messages.LogStream_LOG_STREAM_STDOUT),
			logLine("warning line", messages.LogStream_LOG_STREAM_STDERR),
		},
	})
	peer.hub.DeliverStreamEnd(peer.client, &messages.StreamEnd{
		RequestId: req.RequestId,
		Reason:    messages.StreamEndReason_STREAM_END_REASON_COMPLETED,
	})

	scanner := bufio.NewScanner(resp.Body)
	logEvt := readEvent(t, scanner)
	if logEvt.Name != "log" {
		t.Fatalf("event = %q, want log", logEvt.Name)
	}
	var payload logsEvent
	if err := json.Unmarshal([]byte(logEvt.Data), &payload); err != nil {
		t.Fatalf("unmarshal log event: %v", err)
	}
	if len(payload.Lines) != 2 || payload.Lines[0].Text != "agent started" || payload.Lines[1].Stream != "stderr" {
		t.Errorf("payload = %+v", payload)
	}

	endEvt := readEvent(t, scanner)
	if endEvt.Name != "end" || !strings.Contains(endEvt.Data, `"completed"`) {
		t.Errorf("end event = %+v", endEvt)
	}
}

func TestAgentLogsStream_PermissionsScopedPerAgent(t *testing.T) {
	agent, _ := setupAgentLogsTest(t)
	other := createTestAgentRecord(t, "Other Agent", "other-key", models.AgentStatusOnline, nil)

	tests := []struct {
		name       string
		perms      *rbac.Permissions
		wantStatus int
	}{
		{"read only on agent", rbac.New([]models.RolePermission{grantOn(models.ResourceAgent, models.ActionRead, agent.Id)}), http.StatusForbidden},
		{"inspect on another agent", rbac.New([]models.RolePermission{grantOn(models.ResourceAgent, models.ActionInspect, other.Id)}), http.StatusForbidden},
		{"inspect on all agents", rbac.New([]models.RolePermission{grantAll(models.ResourceAgent, models.ActionInspect)}), http.StatusOK},
		{"inspect on this agent", rbac.New([]models.RolePermission{grantOn(models.ResourceAgent, models.ActionInspect, agent.Id)}), http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newAgentLogServer(t, tt.perms)
			resp, cancel := openStream(t, server, server.URL+"/agents/"+agent.Id+"/logs/stream")
			defer cancel()
			if resp.StatusCode != tt.wantStatus {
				body, _ := io.ReadAll(resp.Body)
				t.Fatalf("status = %d, want %d: %s", resp.StatusCode, tt.wantStatus, body)
			}
		})
	}
}

func TestAgentLogsStream_RejectsOfflineOutdatedAndUnavailable(t *testing.T) {
	t.Run("offline agent", func(t *testing.T) {
		agent, peer := setupAgentLogsTest(t)
		peer.hub.BeginDisconnect(peer.client)
		peer.hub.FinishDisconnect(peer.client)

		server := newAgentLogServer(t, rbac.Admin())
		resp, cancel := openStream(t, server, server.URL+"/agents/"+agent.Id+"/logs/stream")
		defer cancel()
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", resp.StatusCode)
		}
	})

	t.Run("agent without capability needs update", func(t *testing.T) {
		agent, peer := setupAgentLogsTest(t)
		peer.client.SetCapabilities([]string{websocket.CapabilityContainerMonitoring})

		server := newAgentLogServer(t, rbac.Admin())
		resp, cancel := openStream(t, server, server.URL+"/agents/"+agent.Id+"/logs/stream")
		defer cancel()
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422", resp.StatusCode)
		}
	})

	t.Run("agent cannot read its own logs", func(t *testing.T) {
		agent, peer := setupAgentLogsTest(t)
		peer.mu.Lock()
		peer.reject = &messages.StreamEnd{
			Reason:       messages.StreamEndReason_STREAM_END_REASON_UNAVAILABLE,
			ErrorMessage: "agent is not running in a Docker container",
		}
		peer.mu.Unlock()

		server := newAgentLogServer(t, rbac.Admin())
		resp, cancel := openStream(t, server, server.URL+"/agents/"+agent.Id+"/logs/stream")
		defer cancel()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("status = %d, want 200: %s", resp.StatusCode, body)
		}
		scanner := bufio.NewScanner(resp.Body)
		evt := readEvent(t, scanner)
		if evt.Name != "end" {
			t.Fatalf("event = %q, want end", evt.Name)
		}
		var payload streamEndEvent
		if err := json.Unmarshal([]byte(evt.Data), &payload); err != nil {
			t.Fatalf("unmarshal end event: %v", err)
		}
		if payload.Reason != "unavailable" || payload.Error != "Agent is not running in a Docker container" {
			t.Errorf("payload = %+v", payload)
		}
	})

	t.Run("agent fails to open log stream", func(t *testing.T) {
		agent, peer := setupAgentLogsTest(t)
		peer.mu.Lock()
		peer.reject = &messages.StreamEnd{
			Reason:       messages.StreamEndReason_STREAM_END_REASON_ERROR,
			ErrorMessage: "unexpected error",
		}
		peer.mu.Unlock()

		server := newAgentLogServer(t, rbac.Admin())
		resp, cancel := openStream(t, server, server.URL+"/agents/"+agent.Id+"/logs/stream")
		defer cancel()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("status = %d, want 200: %s", resp.StatusCode, body)
		}
		scanner := bufio.NewScanner(resp.Body)
		evt := readEvent(t, scanner)
		if evt.Name != "end" {
			t.Fatalf("event = %q, want end", evt.Name)
		}
		var payload streamEndEvent
		if err := json.Unmarshal([]byte(evt.Data), &payload); err != nil {
			t.Fatalf("unmarshal end event: %v", err)
		}
		if payload.Reason != "unavailable" || payload.Error != "The agent could not read its own logs." {
			t.Errorf("payload = %+v", payload)
		}
	})
}

func TestAgentLogsStream_CancelsOnClientClose(t *testing.T) {
	agent, peer := setupAgentLogsTest(t)
	server := newAgentLogServer(t, rbac.Admin())

	resp, cancel := openStream(t, server, server.URL+"/agents/"+agent.Id+"/logs/stream")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	req := peer.nextReq(t)

	cancel()
	peer.expectCancel(t, req.RequestId)
}

func TestAgentLogsStream_EndsOnAgentDisconnect(t *testing.T) {
	agent, peer := setupAgentLogsTest(t)
	server := newAgentLogServer(t, rbac.Admin())

	resp, cancel := openStream(t, server, server.URL+"/agents/"+agent.Id+"/logs/stream")
	defer cancel()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	peer.nextReq(t)

	peer.hub.BeginDisconnect(peer.client)
	peer.hub.FinishDisconnect(peer.client)

	scanner := bufio.NewScanner(resp.Body)
	evt := readEvent(t, scanner)
	if evt.Name != "end" || !strings.Contains(evt.Data, `"agent_offline"`) {
		t.Errorf("end event = %+v, want agent_offline", evt)
	}
}

func TestAgentLogsStream_StopsWhenPermissionRevoked(t *testing.T) {
	agent, peer := setupAgentLogsTest(t)
	sseKeepAliveInterval = 20 * time.Millisecond

	role := models.Role{Name: "Temp Agent Inspector"}
	if err := gorm.G[models.Role](db.DB).Create(t.Context(), &role); err != nil {
		t.Fatalf("create role: %v", err)
	}
	if err := gorm.G[models.RolePermission](db.DB).Create(t.Context(), &models.RolePermission{
		RoleId:     role.Id,
		Resource:   models.ResourceAgent,
		Action:     models.ActionInspect,
		ResourceId: new(agent.Id),
	}); err != nil {
		t.Fatalf("create permission: %v", err)
	}
	if _, err := gorm.G[models.UserRole](db.DB).Where("user_id = ?", streamTestUserID).Delete(t.Context()); err != nil {
		t.Fatalf("clear roles: %v", err)
	}
	if err := gorm.G[models.UserRole](db.DB).Create(t.Context(), &models.UserRole{
		UserId: streamTestUserID,
		RoleId: role.Id,
		Source: models.UserRoleSourceManual,
	}); err != nil {
		t.Fatalf("assign role: %v", err)
	}

	perms, err := rbac.Load(t.Context(), db.DB, streamTestUserID)
	if err != nil {
		t.Fatalf("load perms: %v", err)
	}
	server := newAgentLogServer(t, perms)

	resp, cancel := openStream(t, server, server.URL+"/agents/"+agent.Id+"/logs/stream")
	defer cancel()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	req := peer.nextReq(t)

	if _, err := gorm.G[models.RolePermission](db.DB).Where("role_id = ?", role.Id).Delete(t.Context()); err != nil {
		t.Fatalf("revoke permission: %v", err)
	}

	scanner := bufio.NewScanner(resp.Body)
	evt := readEvent(t, scanner)
	if evt.Name != "unauthorized" {
		t.Fatalf("event = %+v, want unauthorized", evt)
	}
	peer.expectCancel(t, req.RequestId)
}
