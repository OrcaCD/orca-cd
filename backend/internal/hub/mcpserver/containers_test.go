package mcpserver

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/rs/zerolog"
)

const testContainerID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

type fakeAgent struct {
	hub    *websocket.Hub
	client *websocket.Client
}

// connectAgent connects an agent that passes every message of the hub to
// answer.
func connectAgent(t *testing.T, agentID string, capabilities []string, answer func(a *fakeAgent, msg *messages.ServerMessage)) {
	t.Helper()
	useHub(t)

	client, err := websocket.DefaultHub.Register(agentID, nil)
	if err != nil {
		t.Fatalf("failed to register agent: %v", err)
	}
	client.SetCapabilities(capabilities)
	agent := &fakeAgent{hub: websocket.DefaultHub, client: client}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for msg := range client.Send {
			answer(agent, msg)
		}
	}()
	t.Cleanup(func() {
		client.Close()
		<-done
	})
}

// useHub starts a hub without agents and resets the limit of agent calls,
// which all tests share.
func useHub(t *testing.T) {
	t.Helper()
	nop := zerolog.Nop()
	websocket.DefaultHub = websocket.NewHub(&nop)
	previousCalls := remoteCalls
	remoteCalls = newCallLimiter()
	t.Cleanup(func() {
		websocket.DefaultHub = nil
		remoteCalls = previousCalls
	})
}

var monitoring = []string{websocket.CapabilityContainerMonitoring}

func TestListContainers_ShowsWhyAContainerFails(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	connectAgent(t, app.AgentId, monitoring, func(a *fakeAgent, msg *messages.ServerMessage) {
		req := msg.GetContainerListRequest()
		a.hub.ResolveContainerListResult(app.AgentId, &messages.ContainerListResult{
			RequestId: req.GetRequestId(), ApplicationId: req.GetApplicationId(), Success: true,
			Containers: []*messages.ContainerInfo{{
				Id: testContainerID, Name: "web-1", Service: "web", State: "exited", Health: messages.HealthStatus_HEALTH_STATUS_STOPPED,
				ExitCode: 137, OomKilled: true, RestartCount: 4, StartedAtMs: 1_700_000_000_000,
				Ports: []*messages.PortBinding{{PrivatePort: 80, Protocol: "tcp"}},
			}},
		})
	})

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionRead, app.Id)}))
	var out listContainersOutput
	if errText := callTool(t, session, "list_containers", map[string]any{"applicationId": app.Id}, &out); errText != "" {
		t.Fatalf("list_containers failed: %s", errText)
	}
	if len(out.Containers) != 1 {
		t.Fatalf("expected one container, got %+v", out)
	}
	got := out.Containers[0]
	if got.Id != testContainerID[:12] || got.Health != "stopped" || got.ExitCode != 137 || !got.OomKilled || got.RestartCount != 4 {
		t.Errorf("unexpected container: %+v", got)
	}
	if got.StartedAt == nil || got.FinishedAt != nil || len(got.Ports) != 1 || got.Ports[0].PublicPort != 0 {
		t.Errorf("unexpected times or ports: %+v", got)
	}
}

func TestListContainers_ExplainsAgentProblems(t *testing.T) {
	fail := func(a *fakeAgent, msg *messages.ServerMessage) {
		req := msg.GetContainerListRequest()
		a.hub.ResolveContainerListResult(a.client.Id, &messages.ContainerListResult{
			RequestId: req.GetRequestId(), ApplicationId: req.GetApplicationId(), ErrorMessage: "docker daemon unreachable",
		})
	}
	tests := []struct {
		name  string
		setup func(t *testing.T, agentID string)
		want  string
	}{
		{"offline", func(t *testing.T, _ string) { useHub(t) }, "offline"},
		{"too old", func(t *testing.T, agentID string) { connectAgent(t, agentID, nil, fail) }, "too old"},
		{"agent error", func(t *testing.T, agentID string) { connectAgent(t, agentID, monitoring, fail) }, "docker daemon unreachable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestDB(t)
			app := seedApplication(t, "web")
			tt.setup(t, app.AgentId)

			session := connect(t, testUser(), rbac.Admin())
			if errText := callTool(t, session, "list_containers", map[string]any{"applicationId": app.Id}, nil); !strings.Contains(errText, tt.want) {
				t.Errorf("error = %q, want it to contain %q", errText, tt.want)
			}
		})
	}
}

func TestGetContainerStats_ReturnsOneSampleAndClosesTheStream(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	cancelled := make(chan string, 1)
	connectAgent(t, app.AgentId, monitoring, func(a *fakeAgent, msg *messages.ServerMessage) {
		if req := msg.GetContainerStatsRequest(); req != nil {
			a.hub.ResolveStreamStarted(a.client, &messages.StreamStarted{RequestId: req.GetRequestId()})
			a.hub.DeliverStats(a.client, &messages.ContainerStatsSample{
				RequestId: req.GetRequestId(), TimestampMs: 1_700_000_000_000, CpuPercent: math.NaN(), MemUsageBytes: 1024, MemLimitBytes: 4096,
			})
		}
		if cancel := msg.GetStreamCancel(); cancel != nil {
			cancelled <- cancel.GetRequestId()
		}
	})

	session := connect(t, testUser(), rbac.Admin())
	var out containerStatsOutput
	args := map[string]any{"applicationId": app.Id, "containerId": testContainerID[:12]}
	if errText := callTool(t, session, "get_container_stats", args, &out); errText != "" {
		t.Fatalf("get_container_stats failed: %s", errText)
	}
	if out.MemUsageBytes != 1024 || out.MemLimitBytes != 4096 || out.CpuPercent != 0 {
		t.Errorf("unexpected stats: %+v", out)
	}
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Error("expected the stream on the agent to be cancelled")
	}
}

func TestGetContainerStats_Errors(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	connectAgent(t, app.AgentId, monitoring, func(a *fakeAgent, msg *messages.ServerMessage) {
		req := msg.GetContainerStatsRequest()
		if req == nil {
			return
		}
		if strings.HasPrefix(req.GetContainerId(), "f") {
			a.hub.DeliverStreamEnd(a.client, &messages.StreamEnd{RequestId: req.GetRequestId(), Reason: messages.StreamEndReason_STREAM_END_REASON_NOT_FOUND})
			return
		}
		a.hub.ResolveStreamStarted(a.client, &messages.StreamStarted{RequestId: req.GetRequestId()})
		a.hub.DeliverStreamEnd(a.client, &messages.StreamEnd{RequestId: req.GetRequestId(), Reason: messages.StreamEndReason_STREAM_END_REASON_COMPLETED})
	})

	session := connect(t, testUser(), rbac.Admin())
	for containerID, want := range map[string]string{
		"web-1":              "container not found",
		"ffffffffffff":       "container not found",
		testContainerID[:12]: "not running",
	} {
		args := map[string]any{"applicationId": app.Id, "containerId": containerID}
		if errText := callTool(t, session, "get_container_stats", args, nil); !strings.Contains(errText, want) {
			t.Errorf("container %q: error = %q, want it to contain %q", containerID, errText, want)
		}
	}
}

func TestAgentTools_HideApplicationsWithoutPermission(t *testing.T) {
	setupTestDB(t)
	allowed := seedApplication(t, "allowed")
	other := seedApplication(t, "other")
	connectAgent(t, other.AgentId, monitoring, func(*fakeAgent, *messages.ServerMessage) {
		t.Error("the agent must not be asked")
	})

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionRead, allowed.Id)}))
	for _, tool := range []string{"list_containers", "get_container_stats"} {
		args := map[string]any{"applicationId": other.Id}
		if tool == "get_container_stats" {
			args["containerId"] = testContainerID
		}
		if errText := callTool(t, session, tool, args, nil); errText != errApplicationNotFound.Error() {
			t.Errorf("%s error = %q, want %q", tool, errText, errApplicationNotFound.Error())
		}
	}
}

func TestCallLimiter(t *testing.T) {
	limiter := newCallLimiter()
	for range maxRemoteCallsPerUser {
		if !limiter.acquire("user-1") {
			t.Fatal("expected a call below the limit to be allowed")
		}
	}
	if limiter.acquire("user-1") {
		t.Error("expected another call at the same time to be refused")
	}
	if !limiter.acquire("user-2") {
		t.Error("expected another user to be allowed")
	}

	limiter.release("user-1")
	if !limiter.acquire("user-1") {
		t.Error("expected a call to be allowed after another one ended")
	}

	for range maxRemoteCallsPerUser {
		limiter.release("user-1")
	}
	allowed := 0
	for range 100 {
		if limiter.acquire("user-1") {
			allowed++
			limiter.release("user-1")
		}
	}
	if allowed == 0 || allowed > 20 {
		t.Errorf("allowed %d calls in a row, want at most the burst of 20", allowed)
	}
}
