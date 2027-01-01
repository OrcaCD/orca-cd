package mcpserver

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var testLogTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func testLogLine(text string) *messages.LogLine {
	return &messages.LogLine{Timestamp: timestamppb.New(testLogTime), Stream: messages.LogStream_LOG_STREAM_STDOUT, Text: text}
}

// sendLogs answers a logs request with the lines and ends the stream.
func (a *fakeAgent) sendLogs(requestID string, reason messages.StreamEndReason, lines ...*messages.LogLine) {
	a.hub.ResolveStreamStarted(a.client, &messages.StreamStarted{RequestId: requestID})
	if len(lines) > 0 {
		a.hub.DeliverLogs(a.client, &messages.ContainerLogsChunk{RequestId: requestID, Lines: lines})
	}
	a.hub.DeliverStreamEnd(a.client, &messages.StreamEnd{RequestId: requestID, Reason: reason})
}

func TestGetContainerLogs_ReturnsLines(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	// Reading logs must work without decrypting the deployment files.
	if err := db.DB.Exec("UPDATE applications SET additional_files = X'01' WHERE id = ?", app.Id).Error; err != nil {
		t.Fatal(err)
	}
	requests := make(chan *messages.ContainerLogsRequest, 1)
	connectAgent(t, app.AgentId, monitoring, func(a *fakeAgent, msg *messages.ServerMessage) {
		if req := msg.GetContainerLogsRequest(); req != nil {
			requests <- req
			failed := testLogLine("\x1b[31mconnection refused\x1b[0m")
			failed.Stream = messages.LogStream_LOG_STREAM_STDERR
			long := testLogLine("long")
			long.Truncated = true
			a.sendLogs(req.GetRequestId(), messages.StreamEndReason_STREAM_END_REASON_COMPLETED, testLogLine("starting"), failed, long)
		}
	})

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionInspect, app.Id)}))
	var out logsOutput
	args := map[string]any{"applicationId": app.Id, "containerId": testContainerID[:12], "tail": 5, "since": "2026-01-01T00:00:00Z"}
	if errText := callTool(t, session, "get_container_logs", args, &out); errText != "" {
		t.Fatalf("get_container_logs failed: %s", errText)
	}
	want := "2026-01-02T03:04:05Z starting\n2026-01-02T03:04:05Z stderr connection refused\n2026-01-02T03:04:05Z long…\n"
	if out.Logs != want || out.Lines != 3 || out.OmittedLines != 0 || out.Incomplete {
		t.Errorf("unexpected logs: %+v, want %q", out, want)
	}
	req := <-requests
	if req.GetTail() != 5 || req.GetFollow() || req.GetSinceUnixMs() != time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli() {
		t.Errorf("unexpected request: %+v", req)
	}
}

func TestGetContainerLogs_KeepsTheNewestLines(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	connectAgent(t, app.AgentId, monitoring, func(a *fakeAgent, msg *messages.ServerMessage) {
		if req := msg.GetContainerLogsRequest(); req != nil {
			lines := make([]*messages.LogLine, 0, 10)
			for i := range 10 {
				lines = append(lines, testLogLine(fmt.Sprintf("line-%d %s", i, strings.Repeat("x", maxLogBytes/4))))
			}
			a.sendLogs(req.GetRequestId(), messages.StreamEndReason_STREAM_END_REASON_LIMIT, lines...)
		}
	})

	session := connect(t, testUser(), rbac.Admin())
	var out logsOutput
	if errText := callTool(t, session, "get_container_logs", map[string]any{"applicationId": app.Id, "containerId": testContainerID}, &out); errText != "" {
		t.Fatalf("get_container_logs failed: %s", errText)
	}
	if len(out.Logs) > maxLogBytes || !strings.Contains(out.Logs, "line-9") || strings.Contains(out.Logs, "line-0") {
		t.Errorf("expected only the newest lines within the limit, got %d bytes", len(out.Logs))
	}
	if out.Lines+out.OmittedLines != 10 || !out.Incomplete {
		t.Errorf("lines = %d, omitted = %d, incomplete = %v", out.Lines, out.OmittedLines, out.Incomplete)
	}
}

func TestGetContainerLogs_NeedsInspectPermission(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	other := seedApplication(t, "other")
	connectAgent(t, app.AgentId, monitoring, func(*fakeAgent, *messages.ServerMessage) {
		t.Error("the agent must not be asked")
	})

	session := connect(t, testUser(), rbac.New([]models.RolePermission{
		grant(models.ResourceApplication, models.ActionRead, app.Id),
		grant(models.ResourceApplication, models.ActionInspect, other.Id),
	}))
	for _, tool := range []string{"get_container_logs", "inspect_container"} {
		args := map[string]any{"applicationId": app.Id, "containerId": testContainerID}
		if errText := callTool(t, session, tool, args, nil); errText != errApplicationNotFound.Error() {
			t.Errorf("%s error = %q, want %q", tool, errText, errApplicationNotFound.Error())
		}
	}
}

func TestGetContainerLogs_RejectsInvalidInput(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	useHub(t)

	session := connect(t, testUser(), rbac.Admin())
	for _, tt := range []struct {
		containerID string
		tail        int
		want        string
	}{
		{testContainerID, 1001, "tail must be"},
		{testContainerID, -1, "tail must be"},
		{"../etc", 1, "container not found"},
		{testContainerID, 1, "offline"},
	} {
		args := map[string]any{"applicationId": app.Id, "containerId": tt.containerID, "tail": tt.tail}
		if errText := callTool(t, session, "get_container_logs", args, nil); !strings.Contains(errText, tt.want) {
			t.Errorf("container %q, tail %d: error = %q, want it to contain %q", tt.containerID, tt.tail, errText, tt.want)
		}
	}
}

func TestGetAgentLogs(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	other := seedApplication(t, "other")
	unavailable := false
	connectAgent(t, app.AgentId, []string{websocket.CapabilityAgentLogs}, func(a *fakeAgent, msg *messages.ServerMessage) {
		req := msg.GetAgentLogsRequest()
		if req == nil {
			return
		}
		if unavailable {
			a.hub.DeliverStreamEnd(a.client, &messages.StreamEnd{
				RequestId: req.GetRequestId(), Reason: messages.StreamEndReason_STREAM_END_REASON_UNAVAILABLE, ErrorMessage: "the agent runs outside Docker",
			})
			return
		}
		a.sendLogs(req.GetRequestId(), messages.StreamEndReason_STREAM_END_REASON_COMPLETED, testLogLine("connected"))
	})

	session := connect(t, testUser(), rbac.New([]models.RolePermission{
		grant(models.ResourceAgent, models.ActionInspect, app.AgentId),
		grant(models.ResourceAgent, models.ActionRead, other.AgentId),
	}))
	var out logsOutput
	if errText := callTool(t, session, "get_agent_logs", map[string]any{"agentId": app.AgentId}, &out); errText != "" {
		t.Fatalf("get_agent_logs failed: %s", errText)
	}
	if out.Lines != 1 || !strings.Contains(out.Logs, "connected") {
		t.Errorf("unexpected logs: %+v", out)
	}

	unavailable = true
	if errText := callTool(t, session, "get_agent_logs", map[string]any{"agentId": app.AgentId}, nil); !strings.Contains(errText, "outside Docker") {
		t.Errorf("error = %q, want the reason of the agent", errText)
	}
	for _, id := range []string{other.AgentId, "does-not-exist"} {
		if errText := callTool(t, session, "get_agent_logs", map[string]any{"agentId": id}, nil); errText != errAgentNotFound.Error() {
			t.Errorf("agent %q: error = %q, want %q", id, errText, errAgentNotFound.Error())
		}
	}
}

func TestInspectContainer(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	connectAgent(t, app.AgentId, monitoring, func(a *fakeAgent, msg *messages.ServerMessage) {
		if req := msg.GetContainerInspectRequest(); req != nil {
			a.hub.ResolveContainerInspectResult(a.client.Id, &messages.ContainerInspectResult{
				RequestId: req.GetRequestId(), ApplicationId: req.GetApplicationId(), Success: true, InspectJson: `{"HostConfig":{"Memory":536870912}}`,
			})
		}
	})

	session := connect(t, testUser(), rbac.Admin())
	var out inspectContainerOutput
	if errText := callTool(t, session, "inspect_container", map[string]any{"applicationId": app.Id, "containerId": testContainerID}, &out); errText != "" {
		t.Fatalf("inspect_container failed: %s", errText)
	}
	hostConfig, ok := out.Inspect["HostConfig"].(map[string]any)
	if !ok || hostConfig["Memory"] != float64(536870912) {
		t.Errorf("unexpected inspect output: %+v", out.Inspect)
	}
}
