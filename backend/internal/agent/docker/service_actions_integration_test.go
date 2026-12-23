//go:build integration

package docker

import (
	"context"
	"io"
	"maps"
	"strings"
	"testing"
	"time"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog"
)

func deployForServiceActions(t *testing.T, appID, composeFile string) *Client {
	t.Helper()
	c, err := New(zerolog.Nop(), t.TempDir(), nil, false)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(c.Close)
	if !c.Ready() {
		t.Skip("needs a Docker daemon")
	}
	t.Cleanup(func() {
		if err := c.Remove(context.Background(), DeleteRequest{ApplicationID: appID, ApplicationName: appID}); err != nil {
			t.Errorf("Remove: %v", err)
		}
	})
	if err := c.Deploy(t.Context(), DeployRequest{ApplicationID: appID, ApplicationName: appID, ComposeFile: composeFile}); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	return c
}

func runServiceAction(t *testing.T, c *Client, appID string, action messages.ServiceAction, services ...string) {
	t.Helper()
	if err := c.RunServiceAction(t.Context(), appID, action, services); err != nil {
		t.Fatalf("%v %v: %v", action, services, err)
	}
}

func inspectServices(t *testing.T, c *Client, appID string) map[string]container.InspectResponse {
	t.Helper()
	items, err := listApplicationContainers(t.Context(), c.cli.Client(), appID)
	if err != nil {
		t.Fatalf("list containers: %v", err)
	}
	services := make(map[string]container.InspectResponse, len(items))
	for _, item := range items {
		result, err := c.cli.Client().ContainerInspect(t.Context(), item.ID, client.ContainerInspectOptions{})
		if err != nil {
			t.Fatalf("inspect container: %v", err)
		}
		services[item.Labels[api.ServiceLabel]] = result.Container
	}
	return services
}

func TestRunServiceAction_LeavesOtherServicesAlone(t *testing.T) {
	const appID = "orcacd-it-dependencies"
	c := deployForServiceActions(t, appID, `services:
  web:
    image: busybox:1.37
    command: sleep infinity
    stop_grace_period: 0s
    depends_on:
      db:
        condition: service_started
        restart: true
      migrate:
        condition: service_completed_successfully
  db:
    image: busybox:1.37
    command: sleep infinity
    stop_grace_period: 0s
  migrate:
    image: busybox:1.37
    command: "true"
`)
	requireStates := func(want map[string]container.ContainerState) {
		t.Helper()
		got := map[string]container.ContainerState{}
		for service, info := range inspectServices(t, c, appID) {
			got[service] = info.State.Status
		}
		if !maps.Equal(got, want) {
			t.Fatalf("states = %v, want %v", got, want)
		}
	}
	const running, exited = container.StateRunning, container.StateExited
	migratedAt := inspectServices(t, c, appID)["migrate"].State.StartedAt

	runServiceAction(t, c, appID, messages.ServiceAction_SERVICE_ACTION_STOP)
	requireStates(map[string]container.ContainerState{"web": exited, "db": exited, "migrate": exited})

	runServiceAction(t, c, appID, messages.ServiceAction_SERVICE_ACTION_START, "web")
	requireStates(map[string]container.ContainerState{"web": running, "db": exited, "migrate": exited})
	webStartedAt := inspectServices(t, c, appID)["web"].State.StartedAt

	runServiceAction(t, c, appID, messages.ServiceAction_SERVICE_ACTION_RESTART, "db")
	requireStates(map[string]container.ContainerState{"web": running, "db": running, "migrate": exited})

	services := inspectServices(t, c, appID)
	if got := services["web"].State.StartedAt; got != webStartedAt {
		t.Errorf("restarting db restarted web")
	}
	if got := services["migrate"].State.StartedAt; got != migratedAt {
		t.Errorf("migrate ran again")
	}

	runServiceAction(t, c, appID, messages.ServiceAction_SERVICE_ACTION_STOP, "db")
	requireStates(map[string]container.ContainerState{"web": running, "db": exited, "migrate": exited})
}

func TestRunServiceAction_RunsLifecycleHooks(t *testing.T) {
	const appID = "orcacd-it-hooks"
	c := deployForServiceActions(t, appID, `services:
  web:
    image: busybox:1.37
    command: sleep infinity
    stop_grace_period: 0s
    pre_start:
      - command: ["true"]
    post_start:
      - command: ["sh", "-c", "echo post_start > /proc/1/fd/1"]
    pre_stop:
      - command: ["sh", "-c", "echo pre_stop > /proc/1/fd/1"]
`)
	requireHooks := func(want ...string) {
		t.Helper()
		var got string
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if got = containerOutput(t, c, inspectServices(t, c, appID)["web"].ID); got == strings.Join(want, "\n") {
				return
			}
		}
		t.Fatalf("hooks ran = %q, want %q", got, want)
	}
	requireHooks("post_start")

	runServiceAction(t, c, appID, messages.ServiceAction_SERVICE_ACTION_RESTART)
	requireHooks("post_start", "pre_stop", "post_start")

	runServiceAction(t, c, appID, messages.ServiceAction_SERVICE_ACTION_STOP)
	requireHooks("post_start", "pre_stop", "post_start", "pre_stop")

	runServiceAction(t, c, appID, messages.ServiceAction_SERVICE_ACTION_START)
	requireHooks("post_start", "pre_stop", "post_start", "pre_stop", "post_start")

	runServiceAction(t, c, appID, messages.ServiceAction_SERVICE_ACTION_STOP)
	runServiceAction(t, c, appID, messages.ServiceAction_SERVICE_ACTION_RESTART)
	requireHooks("post_start", "pre_stop", "post_start", "pre_stop", "post_start", "pre_stop", "post_start")
}

func TestRunServiceAction_StopsContainersThatCannotRunTheirHook(t *testing.T) {
	const appID = "orcacd-it-unhookable"
	c := deployForServiceActions(t, appID, `services:
  looping:
    image: busybox:1.37
    command: "false"
    restart: always
    pre_stop:
      - command: ["true"]
  paused:
    image: busybox:1.37
    command: sleep infinity
    stop_grace_period: 0s
    pre_stop:
      - command: ["true"]
  other:
    image: busybox:1.37
    command: sleep infinity
    stop_grace_period: 0s
`)
	if _, err := c.cli.Client().ContainerPause(t.Context(), inspectServices(t, c, appID)["paused"].ID, client.ContainerPauseOptions{}); err != nil {
		t.Fatalf("pause container: %v", err)
	}
	// Docker doubles the restart delay each time, so after a few restarts the
	// container stays in the restarting state long enough for the stop.
	deadline := time.Now().Add(30 * time.Second)
	for {
		looping := inspectServices(t, c, appID)["looping"]
		if looping.RestartCount >= 5 && looping.State.Status == container.StateRestarting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("container is %s after %d restarts, want it to crash-loop", looping.State.Status, looping.RestartCount)
		}
		time.Sleep(50 * time.Millisecond)
	}

	runServiceAction(t, c, appID, messages.ServiceAction_SERVICE_ACTION_STOP, "looping", "paused")

	services := inspectServices(t, c, appID)
	for _, name := range []string{"looping", "paused"} {
		if status := services[name].State.Status; status != container.StateExited {
			t.Errorf("%s is %s, want exited", name, status)
		}
	}
	if status := services["other"].State.Status; status != container.StateRunning {
		t.Errorf("other is %s, want running", status)
	}
}

func containerOutput(t *testing.T, c *Client, containerID string) string {
	t.Helper()
	logs, err := c.cli.Client().ContainerLogs(t.Context(), containerID, client.ContainerLogsOptions{ShowStdout: true})
	if err != nil {
		t.Fatalf("read logs: %v", err)
	}
	defer func() { _ = logs.Close() }()
	var output strings.Builder
	if _, err := stdcopy.StdCopy(&output, io.Discard, logs); err != nil {
		t.Fatalf("read logs: %v", err)
	}
	return strings.TrimSpace(output.String())
}
