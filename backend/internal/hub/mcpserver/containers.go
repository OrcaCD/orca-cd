package mcpserver

import (
	"context"
	"errors"
	"math"
	"regexp"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var listContainersTool = &mcp.Tool{
	Name: "list_containers",
	Description: "Lists the containers of an application as they are on the Docker host right now: state, health, restarts, exit code, whether they ran out of memory, image and ports. " +
		"Use it to find out why an application is unhealthy.",
	Annotations: &mcp.ToolAnnotations{Title: "List containers", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

var getContainerStatsTool = &mcp.Tool{
	Name:        "get_container_stats",
	Description: "Measures the CPU, memory and network usage of a running container once, which takes a few seconds. Call it again to see how the usage changes.",
	Annotations: &mcp.ToolAnnotations{Title: "Get container stats", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

// containerIDPattern matches the full ID or a prefix of at least 12 characters.
var containerIDPattern = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

const shortContainerIDLength = 12

type containerInput struct {
	ApplicationId string `json:"applicationId" jsonschema:"the id of the application"`
	ContainerId   string `json:"containerId" jsonschema:"the id of the container from list_containers"`
}

type containerPort struct {
	Ip          string `json:"ip,omitempty"`
	PublicPort  uint32 `json:"publicPort,omitempty" jsonschema:"left out when the port is not published"`
	PrivatePort uint32 `json:"privatePort"`
	Protocol    string `json:"protocol"`
}

type containerSummary struct {
	Id                  string          `json:"id"`
	Name                string          `json:"name"`
	Service             string          `json:"service" jsonschema:"the compose service"`
	State               string          `json:"state" jsonschema:"the Docker state, like running or exited"`
	Health              string          `json:"health"`
	HealthFailingStreak int32           `json:"healthFailingStreak,omitempty" jsonschema:"how many health checks failed in a row"`
	Image               string          `json:"image"`
	RestartCount        int32           `json:"restartCount"`
	RestartPolicy       string          `json:"restartPolicy,omitempty"`
	ExitCode            int32           `json:"exitCode" jsonschema:"only meaningful for a container that exited"`
	OomKilled           bool            `json:"oomKilled,omitempty" jsonschema:"the container was killed for using too much memory"`
	Error               string          `json:"error,omitempty" jsonschema:"why the container could not start"`
	CpuLimit            float64         `json:"cpuLimit,omitempty" jsonschema:"the CPUs the container may use, left out without a limit"`
	StartedAt           *time.Time      `json:"startedAt,omitempty"`
	FinishedAt          *time.Time      `json:"finishedAt,omitempty"`
	Ports               []containerPort `json:"ports"`
}

type listContainersOutput struct {
	Containers []containerSummary `json:"containers"`
}

type containerStatsOutput struct {
	MeasuredAt    time.Time `json:"measuredAt"`
	CpuPercent    float64   `json:"cpuPercent" jsonschema:"relative to one core, so it can exceed 100"`
	OnlineCpus    uint32    `json:"onlineCpus"`
	MemUsageBytes uint64    `json:"memUsageBytes"`
	MemLimitBytes uint64    `json:"memLimitBytes" jsonschema:"the memory of the host when the container has no limit"`
	NetRxBytes    uint64    `json:"netRxBytes" jsonschema:"received since the container started"`
	NetTxBytes    uint64    `json:"netTxBytes" jsonschema:"sent since the container started"`
	Pids          uint64    `json:"pids"`
}

func (c *caller) listContainers(ctx context.Context, _ *mcp.CallToolRequest, in applicationInput) (*mcp.CallToolResult, listContainersOutput, error) {
	application, err := c.loadMonitoredApplication(ctx, in.ApplicationId, models.ActionRead)
	if err != nil {
		return nil, listContainersOutput{}, err
	}

	result, err := websocket.DefaultHub.ListContainers(ctx, application.AgentId, application.Id)
	if err != nil {
		return nil, listContainersOutput{}, agentCallError(application.AgentId, err)
	}
	if !result.GetSuccess() {
		return nil, listContainersOutput{}, agentFailure(result.GetErrorMessage(), "the agent failed to list the containers")
	}

	output := listContainersOutput{Containers: make([]containerSummary, 0, len(result.GetContainers()))}
	for _, container := range result.GetContainers() {
		if container != nil {
			output.Containers = append(output.Containers, toContainerSummary(container))
		}
	}
	return nil, output, nil
}

func (c *caller) getContainerStats(ctx context.Context, _ *mcp.CallToolRequest, in containerInput) (*mcp.CallToolResult, containerStatsOutput, error) {
	if !containerIDPattern.MatchString(in.ContainerId) {
		return nil, containerStatsOutput{}, errContainerAbsent
	}
	application, err := c.loadMonitoredApplication(ctx, in.ApplicationId, models.ActionRead)
	if err != nil {
		return nil, containerStatsOutput{}, err
	}

	stream, err := websocket.DefaultHub.OpenStats(ctx, application.AgentId, application.Id, in.ContainerId)
	if err != nil {
		return nil, containerStatsOutput{}, agentCallError(application.AgentId, err)
	}
	defer stream.Close()

	for {
		select {
		case frame, open := <-stream.Frames():
			switch {
			case !open && stream.Err() != nil:
				return nil, containerStatsOutput{}, agentCallError(application.AgentId, stream.Err())
			case !open || frame.End != nil:
				return nil, containerStatsOutput{}, errors.New("the container has no stats, it is probably not running")
			case frame.Stats != nil:
				return nil, toContainerStats(frame.Stats), nil
			}
		case <-ctx.Done():
			return nil, containerStatsOutput{}, errAgentTimeout
		}
	}
}

// loadMonitoredApplication loads an application whose agent can answer
// requests about its containers.
func (c *caller) loadMonitoredApplication(ctx context.Context, id string, action models.PermissionAction) (*models.Application, error) {
	application, err := c.loadApplication(ctx, id, action)
	if err != nil {
		return nil, err
	}
	if err := requireAgent(application.AgentId, websocket.CapabilityContainerMonitoring); err != nil {
		return nil, err
	}
	return application, nil
}

func toContainerSummary(container *messages.ContainerInfo) containerSummary {
	id := container.GetId()
	summary := containerSummary{
		Id:                  id[:min(len(id), shortContainerIDLength)],
		Name:                container.GetName(),
		Service:             container.GetService(),
		State:               container.GetState(),
		Health:              string(containerHealth(container.GetHealth())),
		HealthFailingStreak: container.GetHealthFailingStreak(),
		Image:               container.GetImage(),
		RestartCount:        container.GetRestartCount(),
		RestartPolicy:       container.GetRestartPolicy(),
		ExitCode:            container.GetExitCode(),
		OomKilled:           container.GetOomKilled(),
		Error:               container.GetError(),
		CpuLimit:            container.GetCpuLimit(),
		StartedAt:           millisToTime(container.GetStartedAtMs()),
		FinishedAt:          millisToTime(container.GetFinishedAtMs()),
		Ports:               make([]containerPort, 0, len(container.GetPorts())),
	}
	for _, port := range container.GetPorts() {
		summary.Ports = append(summary.Ports, containerPort{
			Ip:          port.GetIp(),
			PublicPort:  port.GetPublicPort(),
			PrivatePort: port.GetPrivatePort(),
			Protocol:    port.GetProtocol(),
		})
	}
	return summary
}

func containerHealth(health messages.HealthStatus) models.HealthStatus {
	switch health {
	case messages.HealthStatus_HEALTH_STATUS_HEALTHY:
		return models.Healthy
	case messages.HealthStatus_HEALTH_STATUS_UNHEALTHY:
		return models.Unhealthy
	case messages.HealthStatus_HEALTH_STATUS_STOPPED:
		return models.Stopped
	default:
		return models.UnknownHealth
	}
}

func toContainerStats(sample *messages.ContainerStatsSample) containerStatsOutput {
	// JSON has no NaN or infinity, encoding the result would fail.
	cpu := sample.GetCpuPercent()
	if math.IsNaN(cpu) || math.IsInf(cpu, 0) {
		cpu = 0
	}
	return containerStatsOutput{
		MeasuredAt:    time.UnixMilli(sample.GetTimestampMs()).UTC(),
		CpuPercent:    cpu,
		OnlineCpus:    sample.GetOnlineCpus(),
		MemUsageBytes: sample.GetMemUsageBytes(),
		MemLimitBytes: sample.GetMemLimitBytes(),
		NetRxBytes:    sample.GetNetRxBytes(),
		NetTxBytes:    sample.GetNetTxBytes(),
		Pids:          sample.GetPids(),
	}
}

// millisToTime returns nil for the zero value the agent sends for unset times.
func millisToTime(ms int64) *time.Time {
	if ms <= 0 {
		return nil
	}
	t := time.UnixMilli(ms).UTC()
	return &t
}
