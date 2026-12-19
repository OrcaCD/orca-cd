package websocket

import (
	"slices"
	"strings"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

func loadAgent(t *testing.T, id string) models.Agent {
	t.Helper()
	agent, err := gorm.G[models.Agent](db.DB).Where("id = ?", id).First(t.Context())
	if err != nil {
		t.Fatalf("load agent %s: %v", id, err)
	}
	return agent
}

func TestHandleAgentInfo_StoresVersions(t *testing.T) {
	setupHandlerTestEnv(t)
	agent := createTestAgent(t, "key-1")
	other := createTestAgent(t, "key-2")

	nop := zerolog.Nop()
	handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{
		Version:       " v0.5.0 ",
		DockerVersion: "28.1.1",
	}, &nop)

	got := loadAgent(t, agent.Id)
	if got.Version != "v0.5.0" {
		t.Errorf("expected version %q, got %q", "v0.5.0", got.Version)
	}
	if got.DockerVersion != "28.1.1" {
		t.Errorf("expected docker version %q, got %q", "28.1.1", got.DockerVersion)
	}
	if got.Name.String() != "test-agent" {
		t.Errorf("agent name must be untouched, got %q", got.Name.String())
	}

	if untouched := loadAgent(t, other.Id); untouched.Version != "" || untouched.DockerVersion != "" {
		t.Errorf("other agent must be untouched, got %q / %q", untouched.Version, untouched.DockerVersion)
	}
}

func TestHandleAgentInfo_ClearsMissingDockerVersion(t *testing.T) {
	setupHandlerTestEnv(t)
	agent := createTestAgent(t, "key-1")
	nop := zerolog.Nop()
	client := &Client{Id: agent.Id}

	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Version: "v0.5.0", DockerVersion: "28.1.1"}, &nop)
	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Version: "v0.6.0"}, &nop)

	got := loadAgent(t, agent.Id)
	if got.Version != "v0.6.0" {
		t.Errorf("expected version %q, got %q", "v0.6.0", got.Version)
	}
	if got.DockerVersion != "" {
		t.Errorf("expected docker version to be cleared, got %q", got.DockerVersion)
	}
}

func TestHandleAgentInfo_SetsStatusFromDockerReachability(t *testing.T) {
	setupHandlerTestEnv(t)
	agent := createTestAgent(t, "key-1")
	nop := zerolog.Nop()
	client := &Client{Id: agent.Id}

	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Version: "v0.5.0", DockerUnreachable: true}, &nop)
	if got := loadAgent(t, agent.Id); got.Status != models.AgentStatusError {
		t.Errorf("expected status %d while Docker is unreachable, got %d", models.AgentStatusError, got.Status)
	}

	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Version: "v0.5.0", DockerVersion: "28.1.1"}, &nop)
	if got := loadAgent(t, agent.Id); got.Status != models.AgentStatusOnline {
		t.Errorf("expected status %d once Docker is reachable again, got %d", models.AgentStatusOnline, got.Status)
	}
}

func TestHandleAgentInfo_AgentWithoutDockerReachabilityStaysOnline(t *testing.T) {
	setupHandlerTestEnv(t)
	agent := createTestAgent(t, "key-1")
	nop := zerolog.Nop()

	// Agents that predate the docker_unreachable field never set it.
	handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{Version: "v0.4.0", DockerVersion: "28.1.1"}, &nop)
	if got := loadAgent(t, agent.Id); got.Status != models.AgentStatusOnline {
		t.Errorf("expected status %d for an agent that does not report Docker reachability, got %d", models.AgentStatusOnline, got.Status)
	}
}

func TestHandleAgentInfo_TruncatesLongVersions(t *testing.T) {
	setupHandlerTestEnv(t)
	agent := createTestAgent(t, "key-1")
	nop := zerolog.Nop()

	handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{
		Version: strings.Repeat("a", maxReportedVersionLength*2),
	}, &nop)

	if got := loadAgent(t, agent.Id); len(got.Version) != maxReportedVersionLength {
		t.Errorf("expected version length %d, got %d", maxReportedVersionLength, len(got.Version))
	}
}

func TestHandleAgentInfo_NilIsIgnored(t *testing.T) {
	setupHandlerTestEnv(t)
	agent := createTestAgent(t, "key-1")
	nop := zerolog.Nop()

	handleAgentInfo(t.Context(), &Client{Id: agent.Id}, nil, &nop)

	if got := loadAgent(t, agent.Id); got.Version != "" {
		t.Errorf("expected empty version, got %q", got.Version)
	}
}

func TestHandleAgentInfo_StoresCapabilities(t *testing.T) {
	setupHandlerTestEnv(t)
	agent := createTestAgent(t, "key-1")
	nop := zerolog.Nop()
	h := NewHub(&nop)
	client := registerEnvTestClient(t, h)
	client.Id = agent.Id

	if h.HasCapability("agent-1", CapabilityContainerMonitoring) {
		t.Fatal("capability reported before the agent advertised it")
	}

	handleAgentInfo(t.Context(), client, &messages.AgentInfo{
		Version:      "v0.5.0",
		Capabilities: []string{CapabilityContainerMonitoring, CapabilityAgentLogs},
	}, &nop)

	if !h.HasCapability("agent-1", CapabilityContainerMonitoring) {
		t.Error("expected container-monitoring capability")
	}
	if !h.HasCapability("agent-1", CapabilityAgentLogs) {
		t.Error("expected agent-logs capability")
	}
	if got := h.Capabilities("agent-1"); !slices.Equal(got, []string{CapabilityContainerMonitoring, CapabilityAgentLogs}) {
		t.Errorf("Capabilities = %v", got)
	}
	if h.HasCapability("agent-1", "something-else") {
		t.Error("unadvertised capability reported")
	}
	if h.HasCapability("missing", CapabilityContainerMonitoring) {
		t.Error("capability reported for an unknown agent")
	}
	if got := h.Capabilities("missing"); len(got) != 0 {
		t.Errorf("Capabilities(missing) = %v, want empty", got)
	}

	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Version: "v0.5.0"}, &nop)
	if h.HasCapability("agent-1", CapabilityContainerMonitoring) || h.HasCapability("agent-1", CapabilityAgentLogs) {
		t.Error("capabilities must be dropped when no longer advertised")
	}
}

func TestHandleAgentInfo_BoundsCapabilities(t *testing.T) {
	setupHandlerTestEnv(t)
	agent := createTestAgent(t, "key-1")
	nop := zerolog.Nop()
	client := &Client{Id: agent.Id}

	capabilities := make([]string, 0, maxReportedCapabilities+10)
	for range maxReportedCapabilities + 10 {
		capabilities = append(capabilities, "cap")
	}
	capabilities = append(capabilities, CapabilityContainerMonitoring)
	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Capabilities: capabilities}, &nop)

	if client.hasCapability(CapabilityContainerMonitoring) {
		t.Error("capabilities beyond the limit must be ignored")
	}
}

func TestClientHasCapability_ZeroValue(t *testing.T) {
	if (&Client{}).hasCapability(CapabilityContainerMonitoring) {
		t.Error("a client that sent no agent info has no capabilities")
	}
}

func TestHandleAgentInfo_ResendsSettingsForDisabledAutoUpdates(t *testing.T) {
	setupImagePollTestEnv(t)
	if err := db.DB.AutoMigrate(&models.Settings{}); err != nil {
		t.Fatalf("migrate settings: %v", err)
	}
	agent := createTestAgent(t, "key-1")
	nop := zerolog.Nop()
	h := NewHub(&nop)
	DefaultHub = h
	t.Cleanup(func() { DefaultHub = nil })
	conn := newTestWSConn(t)
	t.Cleanup(func() { _ = conn.Close() })
	client, err := h.Register(agent.Id, conn)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	app := createTestApplication(t, agent.Id)

	// Without services without automatic updates nothing is sent again.
	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Capabilities: []string{CapabilitySelectiveImageUpdates}}, &nop)
	select {
	case msg := <-client.Send:
		t.Fatalf("expected no message, got %T", msg.Payload)
	default:
	}

	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("AutoUpdateDisabledServices", "ImagePollEnabled").
		Updates(t.Context(), models.Application{AutoUpdateDisabledServices: []string{"db"}, ImagePollEnabled: true}); err != nil {
		t.Fatalf("update application: %v", err)
	}
	// An agent without the capability keeps the paused settings it got on connect.
	handleAgentInfo(t.Context(), client, &messages.AgentInfo{}, &nop)
	select {
	case msg := <-client.Send:
		t.Fatalf("expected no message, got %T", msg.Payload)
	default:
	}

	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Capabilities: []string{CapabilitySelectiveImageUpdates}}, &nop)
	settings := receiveServerMessage(t, client).GetAgentSettings()
	if poll := settings.GetImagePollSettings(); len(poll) != 1 || !poll[0].Enabled {
		t.Errorf("expected polling to be enabled again, got %v", poll)
	}
}
