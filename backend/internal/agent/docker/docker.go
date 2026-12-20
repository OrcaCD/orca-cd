package docker

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/docker/cli/cli/command"
	"github.com/docker/cli/cli/flags"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/docker/compose/v5/pkg/compose"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog"
)

const (
	daemonCheckInterval     = 5 * time.Second
	healthResyncInterval    = time.Minute
	hostDirDetectionTimeout = 5 * time.Second
	serverVersionTimeout    = 5 * time.Second
)

type Client struct {
	mu                        sync.RWMutex // protects ready, serverVersion, onDaemonStateChange and host deployments directory state
	log                       zerolog.Logger
	cli                       command.Cli
	compose                   api.Compose
	deploymentsDir            string
	hostDeploymentsDir        string
	hostDirDetectionComplete  bool
	hostDirDetectionPending   chan struct{}
	detectHostDeploymentsDir  func(context.Context) (string, error)
	allowedPrivilegedApps     map[string]struct{}
	restrictMountsToDeployDir bool
	ready                     bool
	serverVersion             string
	onDaemonStateChange       func()
	daemonStateChanged        chan struct{}
	healthWatcher             *healthWatcher
	healthResyncMu            sync.Mutex
	retentionMu               sync.Mutex
	retention                 map[string]imageRetention
	// releaseAgeMu protects the state of the release age policy.
	releaseAgeMu sync.Mutex
	firstSeen    map[string]firstSeenDigest
	waiting      map[string][]string
	versions     map[string]string
	ctx          context.Context
	cancel       context.CancelFunc
	bgWG         sync.WaitGroup
}

func New(log zerolog.Logger, deploymentsDir string, allowedPrivilegedApps map[string]struct{}, restrictMountsToDeployDir bool) (*Client, error) {
	dockerCLI, err := command.NewDockerCli()
	if err != nil {
		return nil, err
	}

	if err := dockerCLI.Initialize(&flags.ClientOptions{}); err != nil {
		return nil, err
	}

	composeSvc, err := compose.NewComposeService(dockerCLI)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		log:            log,
		cli:            dockerCLI,
		compose:        composeSvc,
		deploymentsDir: deploymentsDir,
		detectHostDeploymentsDir: func(ctx context.Context) (string, error) {
			return detectHostDeploymentsDir(ctx, dockerCLI.Client(), func() (string, error) {
				return detectContainerID(os.ReadFile)
			}, deploymentsDir)
		},
		allowedPrivilegedApps:     allowedPrivilegedApps,
		restrictMountsToDeployDir: restrictMountsToDeployDir,
		daemonStateChanged:        make(chan struct{}, 1),
		ctx:                       ctx,
		cancel:                    cancel,
	}
	c.healthWatcher = newHealthWatcher(c)
	c.bgWG.Go(c.runDaemonStateNotifier)

	if c.pingDaemon() {
		c.bgWG.Go(c.startEventLoop)
		c.resyncApplicationHealth()
	} else {
		log.Warn().Msg("Docker daemon unreachable, will keep retrying in the background")
		c.bgWG.Go(c.waitForDaemon)
	}
	c.bgWG.Go(c.startHealthResyncLoop)

	return c, nil
}

func (c *Client) Close() {
	c.cancel()
	c.healthWatcher.stop()
	c.bgWG.Wait()
}

func (c *Client) CLI() command.Cli {
	return c.cli
}

func (c *Client) Compose() api.Compose {
	return c.compose
}

// Ready reports whether the Docker daemon is currently reachable.
func (c *Client) Ready() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ready
}

// ServerVersion returns the Docker engine version determined when the daemon
// last became reachable, or an empty string if it never was.
func (c *Client) ServerVersion() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.serverVersion
}

// SetDaemonStateHandler registers fn to be called whenever the Docker daemon
// becomes reachable or unreachable, e.g. around a daemon restart. fn runs on a
// dedicated goroutine, so it may block without delaying daemon monitoring.
// Changes that happen while fn is running are coalesced into a single further
// call, so fn should read the current state via Ready instead of assuming one.
func (c *Client) SetDaemonStateHandler(fn func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onDaemonStateChange = fn
}

func (c *Client) notifyDaemonStateChange() {
	select {
	case c.daemonStateChanged <- struct{}{}:
	default:
		// A notification is already pending; it will observe the latest state.
	}
}

func (c *Client) runDaemonStateNotifier() {
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.daemonStateChanged:
			c.mu.RLock()
			onDaemonStateChange := c.onDaemonStateChange
			c.mu.RUnlock()
			if onDaemonStateChange != nil {
				onDaemonStateChange()
			}
		}
	}
}

// markUnreachable records that the daemon went away and notifies the state
// handler on the transition from reachable to unreachable.
func (c *Client) markUnreachable(err error) {
	c.mu.Lock()
	wasReady := c.ready
	c.ready = false
	c.mu.Unlock()

	// Requests fail with context.Canceled once the client is closed; that is a
	// shutdown, not an unreachable daemon.
	if !wasReady || c.ctx.Err() != nil {
		return
	}
	c.log.Error().Err(err).Msg("Docker daemon unreachable")
	c.notifyDaemonStateChange()
}

func (c *Client) fetchServerVersion() string {
	ctx, cancel := context.WithTimeout(c.ctx, serverVersionTimeout)
	defer cancel()

	result, err := c.cli.Client().ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		c.log.Warn().Err(err).Msg("failed to determine Docker version")
		return ""
	}
	return result.Version
}

func (c *Client) hostDeploymentsBase() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.hostDeploymentsDir
}

// resolveHostDeploymentsDir returns an error only when ctx is canceled before
// the detection state could be resolved; detection failures themselves are
// logged and retried on the next call.
func (c *Client) resolveHostDeploymentsDir(ctx context.Context) error {
	var detector func(context.Context) (string, error)
	for {
		var pending <-chan struct{}
		var shouldDetect bool
		detector, pending, shouldDetect = c.startHostDeploymentsDirDetection()
		if pending == nil {
			return nil
		}
		if shouldDetect {
			break
		}

		select {
		case <-pending:
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	hostDeploymentsDir, err := runHostDeploymentsDirDetection(ctx, detector)
	c.finishHostDeploymentsDirDetection(hostDeploymentsDir, err)

	if errors.Is(err, errNotContainerized) {
		c.log.Debug().Msg("agent is running outside a container; using local deployment paths")
		return nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		c.log.Debug().Err(err).Msg("could not auto-detect host deployments directory")
		return nil
	}
	c.log.Info().Str("host_deployments_dir", hostDeploymentsDir).Msg("auto-detected host deployments directory")
	return nil
}

func (c *Client) startHostDeploymentsDirDetection() (
	func(context.Context) (string, error),
	<-chan struct{},
	bool,
) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.hostDeploymentsDir != "" || c.hostDirDetectionComplete {
		return nil, nil, false
	}
	if c.hostDirDetectionPending != nil {
		return nil, c.hostDirDetectionPending, false
	}

	pending := make(chan struct{})
	c.hostDirDetectionPending = pending
	return c.detectHostDeploymentsDir, pending, true
}

func runHostDeploymentsDirDetection(
	ctx context.Context,
	detector func(context.Context) (string, error),
) (string, error) {
	if detector == nil {
		return "", errors.New("host deployments directory detector is not configured")
	}

	detectionCtx, cancel := context.WithTimeout(ctx, hostDirDetectionTimeout)
	defer cancel()
	return detector(detectionCtx)
}

func (c *Client) finishHostDeploymentsDirDetection(hostDeploymentsDir string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err == nil {
		c.hostDeploymentsDir = hostDeploymentsDir
		c.hostDirDetectionComplete = true
	} else if errors.Is(err, errNotContainerized) {
		c.hostDirDetectionComplete = true
	}
	pending := c.hostDirDetectionPending
	c.hostDirDetectionPending = nil
	close(pending)
}

func (c *Client) pingDaemon() bool {
	ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
	defer cancel()

	ping, err := c.cli.Client().Ping(ctx, client.PingOptions{NegotiateAPIVersion: true})
	if err != nil {
		c.markUnreachable(err)
		return false
	}
	if err := c.resolveHostDeploymentsDir(c.ctx); err != nil {
		c.log.Debug().Err(err).Msg("host deployments directory detection interrupted")
	}

	c.mu.Lock()
	wasReady := c.ready
	c.ready = true
	c.mu.Unlock()

	if !wasReady {
		// The engine may have been upgraded while it was unreachable.
		serverVersion := c.fetchServerVersion()
		c.mu.Lock()
		c.serverVersion = serverVersion
		c.mu.Unlock()

		c.log.Info().
			Str("api_version", ping.APIVersion).
			Str("docker_version", serverVersion).
			Msg("Docker daemon is reachable")
		c.notifyDaemonStateChange()
	}
	return true
}

// startEventLoop opens an event stream from the Docker daemon and dispatches
// incoming events. When the stream errors out (daemon went away) or is closed
// without an error, it hands off to waitForDaemon, which restarts the stream
// and resyncs health once the daemon answers again. Returning silently would
// leave health updating only on the periodic resync.
func (c *Client) startEventLoop() {
	result := c.cli.Client().Events(c.ctx, client.EventsListOptions{})
	for {
		select {
		case <-c.ctx.Done():
			return
		case msg, ok := <-result.Messages:
			if !ok {
				c.restartEventLoop(nil)
				return
			}
			c.handleEvent(msg)
		case err, ok := <-result.Err:
			if !ok {
				c.restartEventLoop(nil)
				return
			}
			c.restartEventLoop(err)
			return
		}
	}
}

func (c *Client) restartEventLoop(err error) {
	if c.ctx.Err() != nil {
		return
	}
	if err != nil {
		c.markUnreachable(err)
	} else {
		c.log.Warn().Msg("Docker event stream closed unexpectedly, reconnecting")
	}
	c.bgWG.Go(c.waitForDaemon)
}

func (c *Client) handleEvent(msg events.Message) {
	if msg.Type != events.ContainerEventType {
		return
	}
	appID := msg.Actor.Attributes[labelApplicationID]
	if appID == "" || !isHealthRelevantAction(msg.Action) {
		return
	}
	c.healthWatcher.schedule(appID)
}

// resyncApplicationHealth reconciles the watcher's state with the containers
// currently known to Docker, then re-evaluates each active application.
func (c *Client) resyncApplicationHealth() {
	if !c.Ready() {
		return
	}

	c.healthResyncMu.Lock()
	defer c.healthResyncMu.Unlock()
	if !c.Ready() {
		return
	}

	ctx, cancel := context.WithTimeout(c.ctx, healthEvaluateTimeout)
	defer cancel()
	result, err := c.cli.Client().ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", labelApplicationID),
	})
	if err != nil {
		c.log.Error().Err(err).Msg("health resync: failed to list containers")
		return
	}

	appIDs := make(map[string]struct{})
	for _, item := range result.Items {
		if appID := item.Labels[labelApplicationID]; appID != "" {
			appIDs[appID] = struct{}{}
		}
	}
	c.reconcileApplicationHealth(appIDs)
}

func (c *Client) reconcileApplicationHealth(appIDs map[string]struct{}) {
	for appID := range c.healthWatcher.knownApps() {
		if _, active := appIDs[appID]; !active {
			c.healthWatcher.reconcileMissingApplication(appID)
		}
	}
	for appID := range appIDs {
		c.healthWatcher.schedule(appID)
	}
}

// startHealthResyncLoop periodically repairs missed event transitions and
// drops watcher state for applications whose containers disappeared outside
// OrcaCD, for example through a manual docker compose down.
func (c *Client) startHealthResyncLoop() {
	ticker := time.NewTicker(healthResyncInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			c.resyncApplicationHealth()
		}
	}
}

// waitForDaemon polls until the daemon is reachable again, then resumes the event loop.
func (c *Client) waitForDaemon() {
	ticker := time.NewTicker(daemonCheckInterval)
	defer ticker.Stop()
	var ticks int
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			ticks++
			if c.pingDaemon() {
				c.bgWG.Go(c.startEventLoop)
				c.bgWG.Go(c.resyncApplicationHealth)
				return
			}
			if ticks%12 == 0 {
				c.log.Warn().Msg("Docker daemon still unreachable, retrying in the background")
			}
		}
	}
}

// listApplicationContainers lists every container of the application,
// including stopped ones.
var listApplicationContainers = func(ctx context.Context, cli client.APIClient, appID string) ([]container.Summary, error) {
	result, err := cli.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", labelApplicationID+"="+appID),
	})
	if err != nil {
		return nil, err
	}
	return result.Items, nil
}
