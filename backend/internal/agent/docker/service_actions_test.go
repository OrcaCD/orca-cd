package docker

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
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
	project  string
	services []string
}

func stubServiceActions(t *testing.T) *[]serviceActionCall {
	t.Helper()
	origStart, origRestart, origStop := startServices, restartServices, stopServices
	t.Cleanup(func() { startServices, restartServices, stopServices = origStart, origRestart, origStop })

	var calls []serviceActionCall
	startServices = func(_ context.Context, _ api.Compose, project string, options api.StartOptions) error {
		calls = append(calls, serviceActionCall{"start", project, options.AttachTo})
		return nil
	}
	restartServices = func(_ context.Context, _ api.Compose, project string, options api.RestartOptions) error {
		calls = append(calls, serviceActionCall{"restart", project, options.Services})
		return nil
	}
	stopServices = func(_ context.Context, _ api.Compose, project string, options api.StopOptions) error {
		calls = append(calls, serviceActionCall{"stop", project, options.Services})
		return nil
	}
	return &calls
}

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
		want   string
	}{
		{messages.ServiceAction_SERVICE_ACTION_START, "start"},
		{messages.ServiceAction_SERVICE_ACTION_RESTART, "restart"},
		{messages.ServiceAction_SERVICE_ACTION_STOP, "stop"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			c := readyTestClient(t)
			stubApplicationContainers(t, []container.Summary{projectContainer("billing", "web"), projectContainer("billing", "db")})
			calls := stubServiceActions(t)

			if err := c.RunServiceAction(t.Context(), "app-1", tt.action, []string{"web"}); err != nil {
				t.Fatalf("RunServiceAction: %v", err)
			}

			want := []serviceActionCall{{tt.want, "billing", []string{"web"}}}
			if len(*calls) != 1 || (*calls)[0].action != want[0].action || (*calls)[0].project != want[0].project ||
				!slices.Equal((*calls)[0].services, want[0].services) {
				t.Errorf("calls = %+v, want %+v", *calls, want)
			}
		})
	}
}

func TestRunServiceAction_TargetsEveryServiceWhenNoneAreNamed(t *testing.T) {
	c := readyTestClient(t)
	stubApplicationContainers(t, []container.Summary{projectContainer("billing", "web")})
	calls := stubServiceActions(t)

	if err := c.RunServiceAction(t.Context(), "app-1", messages.ServiceAction_SERVICE_ACTION_STOP, nil); err != nil {
		t.Fatalf("RunServiceAction: %v", err)
	}
	if len(*calls) != 1 || len((*calls)[0].services) != 0 {
		t.Errorf("calls = %+v, want one stop without services", *calls)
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
