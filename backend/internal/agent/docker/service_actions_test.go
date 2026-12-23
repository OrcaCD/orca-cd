package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	composetypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func projectContainer(project, service string) container.Summary {
	return container.Summary{Labels: map[string]string{
		api.ProjectLabel: project,
		api.ServiceLabel: service,
		labelManagedBy:   managedByValue,
	}}
}

func stubApplicationContainers(t *testing.T, items []container.Summary) {
	t.Helper()
	orig := listApplicationContainers
	t.Cleanup(func() { listApplicationContainers = orig })
	listApplicationContainers = func(context.Context, client.APIClient, string) ([]container.Summary, error) {
		return items, nil
	}
}

type serviceActionCall struct {
	action   string
	project  *composetypes.Project
	services []string
}

func stubServiceActions(t *testing.T) *[]serviceActionCall {
	t.Helper()
	origStart, origRestart, origStop := startServices, restartServices, stopServices
	t.Cleanup(func() { startServices, restartServices, stopServices = origStart, origRestart, origStop })

	var calls []serviceActionCall
	startServices = func(_ context.Context, _ api.Compose, _ string, options api.StartOptions) error {
		calls = append(calls, serviceActionCall{"start", options.Project, options.AttachTo})
		return nil
	}
	restartServices = func(_ context.Context, _ api.Compose, _ string, options api.RestartOptions) error {
		calls = append(calls, serviceActionCall{"restart", options.Project, options.Services})
		return nil
	}
	stopServices = func(_ context.Context, _ api.Compose, _ string, options api.StopOptions) error {
		calls = append(calls, serviceActionCall{"stop", options.Project, options.Services})
		return nil
	}
	return &calls
}

func writeDeployedCompose(t *testing.T, c *Client, composeFile string) {
	t.Helper()
	dir := filepath.Join(c.deploymentsDir, "billing")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, composeFileName), []byte(composeFile), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

const billingCompose = `services:
  web:
    image: web:1
    env_file: missing.env
    depends_on: [db]
  db:
    image: db:1
`

func readyTestClient(t *testing.T) *Client {
	t.Helper()
	c := newTestClient(t)
	c.mu.Lock()
	c.ready = true
	c.mu.Unlock()
	return c
}

func TestRunServiceAction_RunsComposeOnTheApplicationProject(t *testing.T) {
	tests := []struct {
		action messages.ServiceAction
		want   []string
	}{
		{messages.ServiceAction_SERVICE_ACTION_START, []string{"start"}},
		{messages.ServiceAction_SERVICE_ACTION_RESTART, []string{"restart"}},
		{messages.ServiceAction_SERVICE_ACTION_STOP, []string{"stop", "stop"}},
	}
	for _, tt := range tests {
		t.Run(tt.action.String(), func(t *testing.T) {
			c := readyTestClient(t)
			stubApplicationContainers(t, []container.Summary{projectContainer("billing", "web"), projectContainer("billing", "db")})
			writeDeployedCompose(t, c, billingCompose)
			calls := stubServiceActions(t)

			if err := c.RunServiceAction(t.Context(), "app-1", tt.action, []string{"web"}); err != nil {
				t.Fatalf("RunServiceAction: %v", err)
			}

			var actions []string
			for _, call := range *calls {
				actions = append(actions, call.action)
			}
			if !slices.Equal(actions, tt.want) {
				t.Fatalf("actions = %v, want %v", actions, tt.want)
			}
			project := (*calls)[0].project
			if project.Name != "billing" || !slices.Equal(project.ServiceNames(), []string{"web"}) {
				t.Errorf("project %q has services %v, want only web of billing", project.Name, project.ServiceNames())
			}
			if dependsOn := project.Services["web"].DependsOn; len(dependsOn) != 0 {
				t.Errorf("web still depends on %v", dependsOn)
			}
		})
	}
}

// requireStopWithoutHooks checks that the last call stops services without a
// project, so that compose runs no hooks.
func requireStopWithoutHooks(t *testing.T, calls []serviceActionCall, services ...string) {
	t.Helper()
	if len(calls) == 0 {
		t.Fatal("compose was not called")
	}
	last := calls[len(calls)-1]
	if last.action != "stop" || last.project != nil || !slices.Equal(last.services, services) {
		t.Fatalf("last call = %+v, want a stop of %v without a project", last, services)
	}
}

func TestRunServiceAction_TargetsEveryServiceWhenNoneAreNamed(t *testing.T) {
	c := readyTestClient(t)
	stubApplicationContainers(t, []container.Summary{projectContainer("billing", "web"), projectContainer("billing", "removed")})
	writeDeployedCompose(t, c, billingCompose)
	calls := stubServiceActions(t)

	if err := c.RunServiceAction(t.Context(), "app-1", messages.ServiceAction_SERVICE_ACTION_STOP, nil); err != nil {
		t.Fatalf("RunServiceAction: %v", err)
	}
	requireStopWithoutHooks(t, *calls, "removed", "web")
	// A service that is no longer in the compose file is stopped as well.
	if services := (*calls)[0].project.ServiceNames(); !slices.Equal(services, []string{"removed", "web"}) {
		t.Errorf("services = %v, want every service with a container", services)
	}
}

const hookedCompose = `services:
  web:
    image: web:1
    pre_start:
      - command: ["migrate"]
    post_start:
      - command: ["warm-up"]
    pre_stop:
      - command: ["drain"]
  db:
    image: db:1
`

func TestRunServiceAction_KeepsTheHooks(t *testing.T) {
	for _, action := range []messages.ServiceAction{messages.ServiceAction_SERVICE_ACTION_START, messages.ServiceAction_SERVICE_ACTION_STOP} {
		t.Run(action.String(), func(t *testing.T) {
			c := readyTestClient(t)
			stubApplicationContainers(t, []container.Summary{projectContainer("billing", "web"), projectContainer("billing", "db")})
			writeDeployedCompose(t, c, hookedCompose)
			calls := stubServiceActions(t)

			if err := c.RunServiceAction(t.Context(), "app-1", action, nil); err != nil {
				t.Fatalf("RunServiceAction: %v", err)
			}
			if len(*calls) == 0 {
				t.Fatal("compose was not called")
			}
			web := (*calls)[0].project.Services["web"]
			if len(web.PostStart) != 1 || len(web.PreStop) != 1 {
				t.Errorf("post_start = %v, pre_stop = %v, want both hooks", web.PostStart, web.PreStop)
			}
			if len(web.PreStart) != 0 {
				t.Errorf("pre_start = %v, want none as its containers are gone", web.PreStart)
			}
		})
	}
}

func TestRunServiceAction_RestartStopsServicesWithPreStopHooksFirst(t *testing.T) {
	c := readyTestClient(t)
	stubApplicationContainers(t, []container.Summary{projectContainer("billing", "web"), projectContainer("billing", "db")})
	writeDeployedCompose(t, c, hookedCompose)
	calls := stubServiceActions(t)
	var preStopHooksOnStop int
	recordStop := stopServices
	stopServices = func(ctx context.Context, composeService api.Compose, project string, options api.StopOptions) error {
		preStopHooksOnStop = len(options.Project.Services["web"].PreStop)
		return recordStop(ctx, composeService, project, options)
	}

	if err := c.RunServiceAction(t.Context(), "app-1", messages.ServiceAction_SERVICE_ACTION_RESTART, nil); err != nil {
		t.Fatalf("RunServiceAction: %v", err)
	}

	if len(*calls) != 2 || (*calls)[0].action != "stop" || (*calls)[1].action != "restart" {
		t.Fatalf("calls = %+v, want a stop and a restart", *calls)
	}
	if !slices.Equal((*calls)[0].services, []string{"web"}) || preStopHooksOnStop != 1 {
		t.Errorf("stopped %v with %d pre_stop hooks, want web with its hook", (*calls)[0].services, preStopHooksOnStop)
	}
	restarted := (*calls)[1].project
	if !slices.Equal(restarted.ServiceNames(), []string{"db", "web"}) {
		t.Errorf("restarted %v, want db and web", restarted.ServiceNames())
	}
	if web := restarted.Services["web"]; len(web.PreStop) != 0 || len(web.PostStart) != 1 {
		t.Errorf("restarted with pre_stop = %v, post_start = %v, want only post_start", web.PreStop, web.PostStart)
	}
}

func TestRunServiceAction_RestartFailsWhenAPreStopHookFails(t *testing.T) {
	c := readyTestClient(t)
	stubApplicationContainers(t, []container.Summary{projectContainer("billing", "web")})
	writeDeployedCompose(t, c, hookedCompose)
	calls := stubServiceActions(t)
	hookErr := errors.New("drain failed")
	stopServices = func(context.Context, api.Compose, string, api.StopOptions) error { return hookErr }

	err := c.RunServiceAction(t.Context(), "app-1", messages.ServiceAction_SERVICE_ACTION_RESTART, nil)
	if !errors.Is(err, hookErr) {
		t.Fatalf("err = %v, want %v", err, hookErr)
	}
	if len(*calls) != 0 {
		t.Errorf("the services were restarted: %+v", *calls)
	}
}

var unusableComposeFiles = []struct {
	name        string
	composeFile string
	wantErr     string
}{
	{name: "missing", wantErr: "compose file not found"},
	{name: "broken", composeFile: "services: [", wantErr: "yaml"},
	{name: "violates the policy", composeFile: "services:\n  web:\n    image: web:1\n    privileged: true\n", wantErr: "security policy"},
}

func TestRunServiceAction_StopsWithoutAUsableComposeFile(t *testing.T) {
	for _, tt := range unusableComposeFiles {
		t.Run(tt.name, func(t *testing.T) {
			c := readyTestClient(t)
			stubApplicationContainers(t, []container.Summary{projectContainer("billing", "web"), projectContainer("billing", "db")})
			if tt.composeFile != "" {
				writeDeployedCompose(t, c, tt.composeFile)
			}
			calls := stubServiceActions(t)

			if err := c.RunServiceAction(t.Context(), "app-1", messages.ServiceAction_SERVICE_ACTION_STOP, []string{"web"}); err != nil {
				t.Fatalf("RunServiceAction: %v", err)
			}
			if len(*calls) != 1 {
				t.Fatalf("calls = %+v, want one stop", *calls)
			}
			requireStopWithoutHooks(t, *calls, "web")
		})
	}
}

func TestRunServiceAction_StopFailsWhenAPreStopHookFails(t *testing.T) {
	c := readyTestClient(t)
	stubApplicationContainers(t, []container.Summary{projectContainer("billing", "web")})
	writeDeployedCompose(t, c, hookedCompose)
	hookErr := errors.New("drain failed")
	stubServiceActions(t)
	stopServices = func(_ context.Context, _ api.Compose, _ string, options api.StopOptions) error {
		if options.Project == nil {
			t.Error("the service was stopped despite its failed hook")
		}
		return hookErr
	}

	err := c.RunServiceAction(t.Context(), "app-1", messages.ServiceAction_SERVICE_ACTION_STOP, nil)
	if !errors.Is(err, hookErr) {
		t.Fatalf("err = %v, want %v", err, hookErr)
	}
}

func TestRunServiceAction_ChecksTheDeployedComposeFile(t *testing.T) {
	for _, tt := range unusableComposeFiles {
		t.Run(tt.name, func(t *testing.T) {
			c := readyTestClient(t)
			stubApplicationContainers(t, []container.Summary{projectContainer("billing", "web")})
			if tt.composeFile != "" {
				writeDeployedCompose(t, c, tt.composeFile)
			}
			calls := stubServiceActions(t)

			err := c.RunServiceAction(t.Context(), "app-1", messages.ServiceAction_SERVICE_ACTION_START, nil)
			requireErrorContains(t, err, tt.wantErr)
			if len(*calls) != 0 {
				t.Errorf("compose was called: %+v", *calls)
			}
		})
	}
}

func TestRunServiceAction_Rejects(t *testing.T) {
	oneOff := projectContainer("billing", "migrate")
	oneOff.Labels[api.OneoffLabel] = "True"

	tests := []struct {
		name       string
		containers []container.Summary
		foreign    bool
		action     messages.ServiceAction
		services   []string
		wantErr    string
	}{
		{name: "unknown service", containers: []container.Summary{projectContainer("billing", "web")},
			action: messages.ServiceAction_SERVICE_ACTION_STOP, services: []string{"db"}, wantErr: `no service "db"`},
		{name: "one-off container", containers: []container.Summary{projectContainer("billing", "web"), oneOff},
			action: messages.ServiceAction_SERVICE_ACTION_STOP, services: []string{"migrate"}, wantErr: `no service "migrate"`},
		{name: "no containers", action: messages.ServiceAction_SERVICE_ACTION_START, wantErr: "has no containers"},
		{name: "two projects", containers: []container.Summary{projectContainer("billing", "web"), projectContainer("other", "db")},
			action: messages.ServiceAction_SERVICE_ACTION_STOP, wantErr: "more than one compose project"},
		{name: "project not managed by OrcaCD", containers: []container.Summary{projectContainer("billing", "web")}, foreign: true,
			action: messages.ServiceAction_SERVICE_ACTION_STOP, wantErr: "not managed by OrcaCD"},
		{name: "unspecified action", containers: []container.Summary{projectContainer("billing", "web")},
			action: messages.ServiceAction_SERVICE_ACTION_UNSPECIFIED, wantErr: "unsupported service action"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := readyTestClient(t)
			stubApplicationContainers(t, tt.containers)
			if tt.foreign {
				stubProjectContainers(t, []container.Summary{{Labels: map[string]string{api.ProjectLabel: "billing"}}}, nil)
			}
			writeDeployedCompose(t, c, billingCompose)
			calls := stubServiceActions(t)

			err := c.RunServiceAction(t.Context(), "app-1", tt.action, tt.services)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
			}
			if len(*calls) != 0 {
				t.Errorf("compose was called: %+v", *calls)
			}
		})
	}
}

func TestRunServiceAction_DaemonNotReady(t *testing.T) {
	c := newTestClient(t)
	c.mu.Lock()
	c.ready = false
	c.mu.Unlock()
	calls := stubServiceActions(t)

	err := c.RunServiceAction(t.Context(), "app-1", messages.ServiceAction_SERVICE_ACTION_START, nil)
	if !errors.Is(err, ErrDaemonUnreachable) {
		t.Fatalf("err = %v, want ErrDaemonUnreachable", err)
	}
	if len(*calls) != 0 {
		t.Errorf("compose was called: %+v", *calls)
	}
}

func TestRunServiceAction_ComposeNotInitialized(t *testing.T) {
	c := &Client{}
	err := c.RunServiceAction(t.Context(), "app-1", messages.ServiceAction_SERVICE_ACTION_START, nil)
	requireErrorContains(t, err, "docker compose service is not initialized")
}

func TestRunServiceAction_ListContainersFails(t *testing.T) {
	c := readyTestClient(t)
	listErr := errors.New("connection reset")
	orig := listApplicationContainers
	t.Cleanup(func() { listApplicationContainers = orig })
	listApplicationContainers = func(context.Context, client.APIClient, string) ([]container.Summary, error) {
		return nil, listErr
	}
	calls := stubServiceActions(t)

	err := c.RunServiceAction(t.Context(), "app-1", messages.ServiceAction_SERVICE_ACTION_STOP, nil)
	if !errors.Is(err, listErr) {
		t.Fatalf("err = %v, want %v", err, listErr)
	}
	if len(*calls) != 0 {
		t.Errorf("compose was called: %+v", *calls)
	}
}
