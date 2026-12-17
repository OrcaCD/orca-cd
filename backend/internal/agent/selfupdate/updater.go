package selfupdate

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/cli/cli/command"
	"github.com/docker/cli/cli/flags"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/docker/compose/v5/pkg/compose"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog"
)

const (
	logTailLines = 40

	defaultPollInterval = 3 * time.Second
	healthCheckTimeout  = 15 * time.Second
	restoreTimeout      = 5 * time.Minute
	healthyInARow       = 2
)

type Params struct {
	RequestID     string
	Compose       ComposeProject
	ImageRef      string // ImageRef is already tagged to the new image.
	OldImageID    string
	NewImageID    string
	VerifyTimeout time.Duration `json:"-"`
}

type Updater struct {
	API          API
	Compose      Compose
	Params       Params
	PollInterval time.Duration
	Out          io.Writer

	log *zerolog.Logger
}

func (u *Updater) logger() *zerolog.Logger {
	if u.log == nil {
		out := u.Out
		if out == nil {
			out = os.Stdout
		}
		console := zerolog.ConsoleWriter{
			Out:          out,
			NoColor:      true,
			TimeFormat:   time.RFC3339,
			TimeLocation: time.UTC,
		}
		logger := zerolog.New(console).With().Timestamp().Logger()
		u.log = &logger
	}
	return u.log
}

func (u *Updater) Run(ctx context.Context) Result {
	res := u.run(ctx)
	res.RequestID = u.Params.RequestID
	return res
}

func (u *Updater) run(ctx context.Context) Result {
	res := Result{OldImageID: u.Params.OldImageID}

	current, err := u.agentContainer(ctx)
	if err != nil {
		return failedWith(res, err)
	}
	switch current.Image {
	case u.Params.NewImageID:
		u.logger().Info().Msg("the agent already runs the new image, continuing an update that was interrupted")
	case u.Params.OldImageID:
		if err = u.recreate(ctx, current); err != nil {
			return u.afterFailedRecreate(ctx, err, res)
		}
	default:
		return failedWith(res, fmt.Errorf("the agent container runs the image %s, which is neither the old nor the new one", current.Image))
	}

	if err = u.verify(ctx); err != nil {
		return u.rollback(ctx, err, res)
	}
	u.logger().Info().Msg("the new agent is healthy")
	res.Outcome = OutcomeSucceeded
	return res
}

func failedWith(res Result, err error) Result {
	res.Outcome, res.Error = OutcomeFailed, err.Error()
	return res
}

func (u *Updater) agentContainer(ctx context.Context) (container.InspectResponse, error) {
	project := u.Params.Compose
	filters := make(client.Filters).
		Add("label", api.ProjectLabel+"="+project.Name).
		Add("label", api.ServiceLabel+"="+project.Service).
		Add("label", api.OneoffLabel+"=False")
	list, err := u.API.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: filters})
	if err != nil {
		return container.InspectResponse{}, fmt.Errorf("list the containers of the service: %w", err)
	}

	items := list.Items
	if len(items) > 1 {
		items = slices.DeleteFunc(slices.Clone(items), func(item container.Summary) bool { return item.State != container.StateRunning })
	}
	switch len(items) {
	case 1:
	case 0:
		return container.InspectResponse{}, fmt.Errorf("there is no container for the service %s of the project %s", project.Service, project.Name)
	default:
		return container.InspectResponse{}, fmt.Errorf("the service %s runs %d containers", project.Service, len(items))
	}

	result, err := u.API.ContainerInspect(ctx, items[0].ID, client.ContainerInspectOptions{})
	if err != nil {
		return container.InspectResponse{}, fmt.Errorf("inspect the agent container: %w", err)
	}
	if result.Container.State == nil {
		result.Container.State = &container.State{}
	}
	return result.Container, nil
}

func (u *Updater) loadProject(ctx context.Context) (*types.Project, error) {
	compose := u.Params.Compose
	project, err := u.Compose.LoadProject(ctx, api.ProjectLoadOptions{
		ProjectName: compose.Name,
		ConfigPaths: compose.ConfigFiles,
		WorkingDir:  compose.WorkingDir,
		EnvFiles:    compose.EnvFiles,
		Services:    []string{compose.Service},
	})
	if err != nil {
		return nil, fmt.Errorf("load the Compose project: %w", err)
	}
	service, ok := project.Services[compose.Service]
	if !ok {
		return nil, fmt.Errorf("the Compose project has no service %s", compose.Service)
	}
	service.PullPolicy = types.PullPolicyNever
	service.Build = nil
	project.Services[compose.Service] = service
	return project, nil
}

func (u *Updater) recreate(ctx context.Context, current container.InspectResponse) error {
	project, err := u.loadProject(ctx)
	if err != nil {
		return err
	}
	if err = u.checkUnchanged(project.Services[u.Params.Compose.Service], current); err != nil {
		return err
	}
	u.logger().Info().Str("service", u.Params.Compose.Service).Str("project", u.Params.Compose.Name).Msg("recreating the agent service")
	return u.up(ctx, project)
}

func (u *Updater) up(ctx context.Context, project *types.Project) error {
	return u.Compose.Up(ctx, project, api.UpOptions{
		Create: api.CreateOptions{
			Services:             []string{u.Params.Compose.Service},
			Recreate:             api.RecreateForce,
			RecreateDependencies: api.RecreateNever,
			Inherit:              true,
			IgnoreOrphans:        true,
			QuietPull:            true,
		},
	})
}

func (u *Updater) checkUnchanged(service types.ServiceConfig, current container.InspectResponse) error {
	const hint = ", run `docker compose up -d` to apply the change first"
	if service.Image != u.Params.ImageRef {
		return fmt.Errorf("the Compose file names the image %q, but the agent was started with %q%s", service.Image, u.Params.ImageRef, hint)
	}
	for _, name := range slices.Sorted(maps.Keys(service.Environment)) {
		value := service.Environment[name]
		if value != nil && !slices.Contains(current.Config.Env, name+"="+*value) {
			return fmt.Errorf("the Compose file sets %s differently than the agent was started with, or sets it from a variable of the shell%s", name, hint)
		}
	}
	return nil
}

func (u *Updater) afterFailedRecreate(ctx context.Context, cause error, res Result) Result {
	u.logger().Error().Err(cause).Msg("recreating the agent failed")
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restoreTimeout)
	defer cancel()

	current, err := u.agentContainer(ctx)
	if err != nil || current.Image != u.Params.OldImageID || !current.State.Running {
		return u.rollback(ctx, cause, res)
	}
	u.discardLeftovers(ctx)
	if err = u.retag(ctx); err != nil {
		u.logger().Warn().Err(err).Msg("could not restore the image tag")
	}
	return failedWith(res, cause)
}

func (u *Updater) discardLeftovers(ctx context.Context) {
	project := u.Params.Compose
	list, err := u.API.ContainerList(ctx, client.ContainerListOptions{
		All: true,
		Filters: make(client.Filters).
			Add("label", api.ProjectLabel+"="+project.Name).
			Add("label", api.ServiceLabel+"="+project.Service),
	})
	if err != nil {
		return
	}
	for _, item := range list.Items {
		if item.ImageID == u.Params.NewImageID && item.State != container.StateRunning {
			if _, err = u.API.ContainerRemove(ctx, item.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
				u.logger().Warn().Err(err).Str("container", item.ID).Msg("could not remove the unused container")
			}
		}
	}
}

func (u *Updater) retag(ctx context.Context) error {
	_, err := u.API.ImageTag(ctx, client.ImageTagOptions{Source: u.Params.OldImageID, Target: u.Params.ImageRef})
	if err != nil {
		return fmt.Errorf("could not point %s to the old image again: %w", u.Params.ImageRef, err)
	}
	return nil
}

func (u *Updater) rollback(ctx context.Context, cause error, res Result) Result {
	u.logger().Warn().Err(cause).Msg("rolling back")
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restoreTimeout)
	defer cancel()

	res.Error = cause.Error()
	if current, err := u.agentContainer(ctx); err == nil && current.Image == u.Params.NewImageID {
		res.Log = readLogs(ctx, u.API, current.ID, logTailLines)
	}
	if err := u.restore(ctx); err != nil {
		u.logger().Error().Err(err).Msg("could not restore the old agent")
		res.Outcome = OutcomeFailed
		res.Error = fmt.Sprintf("%v; restoring the old agent failed: %v", cause, err)
		return res
	}
	res.Outcome = OutcomeRolledBack
	return res
}

func (u *Updater) restore(ctx context.Context) error {
	if err := u.retag(ctx); err != nil {
		return err
	}
	project, err := u.loadProject(ctx)
	if err != nil {
		return err
	}
	if err = u.up(ctx, project); err != nil {
		return fmt.Errorf("recreate the agent with the old image: %w", err)
	}
	current, err := u.agentContainer(ctx)
	if err != nil {
		return err
	}
	if current.Image != u.Params.OldImageID || !current.State.Running {
		return fmt.Errorf("the agent container does not run the old image after recreating it")
	}
	return nil
}

func (u *Updater) verify(ctx context.Context) error {
	timeout := cmp.Or(u.Params.VerifyTimeout, VerifyTimeout)
	u.logger().Info().Stringer("timeout", timeout).Msg("waiting for the new agent to become healthy")
	deadline := time.Now().Add(timeout)
	interval := u.PollInterval
	if interval == 0 {
		interval = defaultPollInterval
	}

	passed := 0
	for {
		current, err := u.agentContainer(ctx)
		if err != nil {
			return err
		}
		if current.Image != u.Params.NewImageID {
			return fmt.Errorf("the agent container runs the image %s, not the new one", current.Image)
		}
		if !current.State.Running && !current.State.Restarting {
			return fmt.Errorf("the new agent exited with code %d", current.State.ExitCode)
		}

		if current.State.Running && u.healthy(ctx, current) {
			passed++
			if passed >= healthyInARow {
				return nil
			}
		} else {
			passed = 0
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("the new agent did not become healthy within %s", timeout)
		}
		select {
		case <-time.After(interval):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (u *Updater) healthy(ctx context.Context, current container.InspectResponse) bool {
	ctx, cancel := context.WithTimeout(ctx, healthCheckTimeout)
	defer cancel()

	entrypoint := []string{"/app/agent"}
	if current.Config != nil && len(current.Config.Entrypoint) > 0 {
		entrypoint = current.Config.Entrypoint
	}
	created, err := u.API.ExecCreate(ctx, current.ID, client.ExecCreateOptions{Cmd: append(slices.Clone(entrypoint), "healthcheck")})
	if err != nil {
		u.logger().Warn().Err(err).Msg("health check failed")
		return false
	}
	if _, err = u.API.ExecStart(ctx, created.ID, client.ExecStartOptions{Detach: true}); err != nil {
		u.logger().Warn().Err(err).Msg("health check failed")
		return false
	}
	for {
		result, err := u.API.ExecInspect(ctx, created.ID, client.ExecInspectOptions{})
		if err != nil {
			u.logger().Warn().Err(err).Msg("health check failed")
			return false
		}
		if !result.Running {
			if result.ExitCode != 0 {
				u.logger().Warn().Int("exit_code", result.ExitCode).Msg("health check failed")
			}
			return result.ExitCode == 0
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			return false
		}
	}
}

func Execute(ctx context.Context, params Params, out io.Writer) int {
	res := execute(ctx, params, out)
	res.RequestID = params.RequestID
	line, err := json.Marshal(res)
	if err != nil {
		return 1
	}
	_, _ = fmt.Fprintln(out, string(line))
	return 0
}

func execute(ctx context.Context, params Params, out io.Writer) Result {
	dockerCLI, err := command.NewDockerCli()
	if err == nil {
		err = dockerCLI.Initialize(&flags.ClientOptions{})
	}
	if err != nil {
		return failedWith(Result{}, fmt.Errorf("create the Docker client: %w", err))
	}
	defer func() { _ = dockerCLI.Client().Close() }()
	composeService, err := compose.NewComposeService(dockerCLI)
	if err != nil {
		return failedWith(Result{}, fmt.Errorf("create the Compose service: %w", err))
	}

	updater := &Updater{API: dockerCLI.Client(), Compose: composeService, Params: params, Out: out}
	return updater.Run(ctx)
}
