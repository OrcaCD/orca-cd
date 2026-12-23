package docker

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/compose-spec/compose-go/v2/cli"
	composetypes "github.com/compose-spec/compose-go/v2/types"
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
// services, or of every service when none are named. Other services keep their
// state, even if the named ones depend on them.
func (c *Client) RunServiceAction(ctx context.Context, appID string, action messages.ServiceAction, services []string) error {
	if c.compose == nil {
		return errors.New("docker compose service is not initialized")
	}
	if !c.Ready() {
		return ErrDaemonUnreachable
	}

	projectName, services, err := applicationServices(ctx, c.cli.Client(), appID, services)
	if err != nil {
		return err
	}
	if err := c.ensureProjectManaged(ctx, projectName); err != nil {
		return err
	}
	project, err := c.serviceActionProject(ctx, appID, projectName, services)
	if err != nil {
		// A broken or rejected compose file must not keep an application running.
		if action != messages.ServiceAction_SERVICE_ACTION_STOP {
			return err
		}
		c.log.Warn().Err(err).Str("application_id", appID).Msg("stopping services without their pre_stop hooks")
	}
	defer c.observeApplicationHealth(appID)

	switch action {
	case messages.ServiceAction_SERVICE_ACTION_START:
		return startServices(ctx, c.compose, projectName, api.StartOptions{Project: project})
	case messages.ServiceAction_SERVICE_ACTION_RESTART:
		return c.restartProject(ctx, project)
	case messages.ServiceAction_SERVICE_ACTION_STOP:
		return c.stopProject(ctx, projectName, project, services)
	default:
		return fmt.Errorf("unsupported service action %v", action)
	}
}

// serviceActionProject narrows the deployed compose project to services. It is
// loaded from disk because the container labels don't include the hooks.
func (c *Client) serviceActionProject(ctx context.Context, appID, projectName string, services []string) (*composetypes.Project, error) {
	// The containers already have their environment, so a missing env file must
	// not keep them from being stopped.
	project, _, err := c.loadDeployedProject(ctx, appID, projectName, cli.WithoutEnvironmentResolution)
	if err != nil {
		return nil, err
	}

	for _, name := range services {
		service, ok := project.Services[name]
		if !ok {
			// A failed deployment can leave containers of services that the
			// compose file no longer has.
			service = composetypes.ServiceConfig{Name: name}
		}
		// Compose only creates the containers of pre_start hooks during a
		// deployment and removes them once they ran. Start fails without them.
		service.PreStart = nil
		project.Services[name] = service
	}

	project, err = project.WithSelectedServices(services, composetypes.IgnoreDependencies)
	if err != nil {
		return nil, fmt.Errorf("select services: %w", err)
	}
	return project, nil
}

// stopProject stops services and runs the pre_stop hooks of project, which is
// nil when its compose file can't be used.
func (c *Client) stopProject(ctx context.Context, projectName string, project *composetypes.Project, services []string) error {
	if project != nil {
		if err := stopServices(ctx, c.compose, projectName, api.StopOptions{Project: project}); err != nil {
			return err
		}
	}
	// Compose takes a container that can't run its pre_stop hook, such as a
	// restarting or paused one, for stopped and leaves it alone. Without a
	// project it knows no hooks and stops these containers too.
	return stopServices(ctx, c.compose, projectName, api.StopOptions{Services: services})
}

// restartProject stops services with pre_stop hooks before the restart. Compose
// skips the hooks of stopped containers on stop, but fails on them on restart.
func (c *Client) restartProject(ctx context.Context, project *composetypes.Project) error {
	var hooked []string
	for name, service := range project.Services {
		if len(service.PreStop) > 0 {
			hooked = append(hooked, name)
		}
	}
	if len(hooked) > 0 {
		if err := stopServices(ctx, c.compose, project.Name, api.StopOptions{Project: project, Services: hooked}); err != nil {
			return err
		}
		for _, name := range hooked {
			service := project.Services[name]
			service.PreStop = nil
			project.Services[name] = service
		}
	}
	return restartServices(ctx, c.compose, project.Name, api.RestartOptions{Project: project})
}

// applicationServices returns the compose project of the application's
// containers and the services to act on, which are all of them when none are
// named. It rejects services without a container, so the hub cannot act on
// other projects or services of the host.
func applicationServices(ctx context.Context, dockerCLI client.APIClient, appID string, services []string) (string, []string, error) {
	items, err := listApplicationContainers(ctx, dockerCLI, appID)
	if err != nil {
		return "", nil, fmt.Errorf("list containers: %w", err)
	}

	projectName := ""
	known := make(map[string]struct{}, len(items))
	for _, item := range items {
		if isOneOff(item) {
			continue
		}
		project := item.Labels[api.ProjectLabel]
		if projectName != "" && project != projectName {
			return "", nil, errors.New("the containers of the application belong to more than one compose project")
		}
		projectName = project
		known[item.Labels[api.ServiceLabel]] = struct{}{}
	}
	if projectName == "" {
		return "", nil, errors.New("the application has no containers")
	}

	for _, service := range services {
		if _, ok := known[service]; !ok {
			return "", nil, fmt.Errorf("the application has no service %q", service)
		}
	}
	if len(services) == 0 {
		services = slices.Sorted(maps.Keys(known))
	}
	return projectName, services, nil
}
