package docker

import (
	"context"
	"errors"
	"fmt"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/client"
)

var startServices = func(ctx context.Context, composeService api.Compose, projectName string, options api.StartOptions) error {
	return composeService.Start(ctx, projectName, options)
}

var restartServices = func(ctx context.Context, composeService api.Compose, projectName string, options api.RestartOptions) error {
	return composeService.Restart(ctx, projectName, options)
}

var stopServices = func(ctx context.Context, composeService api.Compose, projectName string, options api.StopOptions) error {
	return composeService.Stop(ctx, projectName, options)
}

// RunServiceAction starts, restarts or stops the existing containers of the
// services, or of every service when none are named. The project is rebuilt
// from the container labels, so the deployed configuration stays as it is.
func (c *Client) RunServiceAction(ctx context.Context, appID string, action messages.ServiceAction, services []string) error {
	if c.compose == nil {
		return errors.New("docker compose service is not initialized")
	}
	if !c.Ready() {
		return ErrDaemonUnreachable
	}

	projectName, err := applicationProject(ctx, c.cli.Client(), appID, services)
	if err != nil {
		return err
	}
	if err := c.ensureProjectManaged(ctx, projectName); err != nil {
		return err
	}
	defer c.observeApplicationHealth(appID)

	switch action {
	case messages.ServiceAction_SERVICE_ACTION_START:
		// Start narrows the project to AttachTo when it rebuilds it from the labels.
		return startServices(ctx, c.compose, projectName, api.StartOptions{AttachTo: services})
	case messages.ServiceAction_SERVICE_ACTION_RESTART:
		return restartServices(ctx, c.compose, projectName, api.RestartOptions{Services: services})
	case messages.ServiceAction_SERVICE_ACTION_STOP:
		return stopServices(ctx, c.compose, projectName, api.StopOptions{Services: services})
	default:
		return fmt.Errorf("unsupported service action %v", action)
	}
}

// applicationProject returns the compose project of the application's
// containers and checks that every service is part of it, so the hub cannot
// act on other projects or services of the host.
func applicationProject(ctx context.Context, cli client.APIClient, appID string, services []string) (string, error) {
	items, err := listApplicationContainers(ctx, cli, appID)
	if err != nil {
		return "", fmt.Errorf("list containers: %w", err)
	}

	projectName := ""
	known := make(map[string]struct{}, len(items))
	for _, item := range items {
		if isOneOff(item) {
			continue
		}
		project := item.Labels[api.ProjectLabel]
		if projectName != "" && project != projectName {
			return "", errors.New("the containers of the application belong to more than one compose project")
		}
		projectName = project
		known[item.Labels[api.ServiceLabel]] = struct{}{}
	}
	if projectName == "" {
		return "", errors.New("the application has no containers")
	}

	for _, service := range services {
		if _, ok := known[service]; !ok {
			return "", fmt.Errorf("the application has no service %q", service)
		}
	}
	return projectName, nil
}
