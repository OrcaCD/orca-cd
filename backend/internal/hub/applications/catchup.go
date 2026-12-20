package applications

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	hubws "github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/OrcaCD/orca-cd/internal/shared/deployfiles"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

const (
	// catchUpMaxConcurrentPerAgent bounds simultaneous catch-up deployments per
	// agent so reconnecting an agent with many pending apps does not flood its
	// WebSocket send buffer or Docker daemon.
	catchUpMaxConcurrentPerAgent = 2
	// catchUpDispatchDelay spaces consecutive catch-up dispatches to one agent.
	catchUpDispatchDelay = 200 * time.Millisecond
	// catchUpSlotTimeout bounds waiting for an in-flight deploy slot if a
	// DeployResult is unexpectedly lost without disconnecting.
	catchUpSlotTimeout = 6 * time.Minute
)

// DefaultCatchUp reconciles applications with CatchUpPending=true once their
// agent reconnects and reports a reachable Docker daemon.
var DefaultCatchUp *CatchUpCoordinator

type catchUpHub interface {
	IsAgentReady(agentID string) bool
	HasCapability(agentID, capability string) bool
}

type catchUpAgentState struct {
	running  bool
	cancel   context.CancelFunc
	inFlight map[string]struct{}
	slotFree chan struct{}
	rerun    bool
}

type appLockEntry struct {
	mu   sync.Mutex
	refs int
}

// CatchUpCoordinator schedules bounded, paced catch-up deployments per agent
// when that agent becomes ready after a disconnect or hub restart.
type CatchUpCoordinator struct {
	log           *zerolog.Logger
	ctx           context.Context
	cancel        context.CancelFunc
	wg            sync.WaitGroup
	stopOnce      sync.Once
	maxConcurrent int
	dispatchDelay time.Duration
	slotTimeout   time.Duration
	hubOverride   catchUpHub

	mu       sync.Mutex
	stopped  bool
	agents   map[string]*catchUpAgentState
	appLocks map[string]*appLockEntry
}

func NewCatchUpCoordinator(log *zerolog.Logger) *CatchUpCoordinator {
	ctx, cancel := context.WithCancel(context.Background()) //nolint:gosec
	return &CatchUpCoordinator{
		log:           log,
		ctx:           ctx,
		cancel:        cancel,
		maxConcurrent: catchUpMaxConcurrentPerAgent,
		dispatchDelay: catchUpDispatchDelay,
		slotTimeout:   catchUpSlotTimeout,
		agents:        make(map[string]*catchUpAgentState),
		appLocks:      make(map[string]*appLockEntry),
	}
}

// LockApplication serializes catch-up dispatch against concurrent repository
// syncs, moves, renames, and deletes for the same application. Safe on nil.
func (c *CatchUpCoordinator) LockApplication(applicationID string) func() {
	if c == nil || applicationID == "" {
		return func() {}
	}
	c.mu.Lock()
	if c.appLocks == nil {
		c.appLocks = make(map[string]*appLockEntry)
	}
	entry := c.appLocks[applicationID]
	if entry == nil {
		entry = &appLockEntry{}
		c.appLocks[applicationID] = entry
	}
	entry.refs++
	c.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		c.mu.Lock()
		entry.refs--
		if entry.refs == 0 && c.appLocks[applicationID] == entry {
			delete(c.appLocks, applicationID)
		}
		c.mu.Unlock()
	}
}

func (c *CatchUpCoordinator) hub() catchUpHub {
	if c.hubOverride != nil {
		return c.hubOverride
	}
	if hubws.DefaultHub == nil {
		return nil
	}
	return hubws.DefaultHub
}

// Schedule starts or queues a catch-up pass for agentID. Concurrent calls for
// the same agent coalesce into at most one follow-up pass.
func (c *CatchUpCoordinator) Schedule(agentID string) {
	if c == nil || agentID == "" || db.DB == nil {
		return
	}
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	state, ok := c.agents[agentID]
	if ok && state.running {
		state.rerun = true
		c.mu.Unlock()
		return
	}
	runCtx, runCancel := context.WithCancel(c.ctx) //nolint:gosec
	if !ok {
		state = &catchUpAgentState{
			inFlight: make(map[string]struct{}),
			slotFree: make(chan struct{}, 1),
		}
		c.agents[agentID] = state
	}
	state.running = true
	state.rerun = false
	state.cancel = runCancel
	// Register with the WaitGroup before unlocking so Stop cannot call Wait
	// concurrently with Add.
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		c.runAgent(runCtx, agentID, state)
	}()
}

// ScheduleIfReady triggers catch-up immediately if agentID has already become
// ready, closing the narrow window where an offline dispatch finishes writing
// catch_up_pending just after the agent reconnects.
func (c *CatchUpCoordinator) ScheduleIfReady(agentID string) {
	if c == nil {
		return
	}
	if hub := c.hub(); hub != nil && hub.IsAgentReady(agentID) {
		c.Schedule(agentID)
	}
}

// CancelAgent aborts any active catch-up pass for agentID after a disconnect.
func (c *CatchUpCoordinator) CancelAgent(agentID string) {
	if c == nil || agentID == "" {
		return
	}
	c.mu.Lock()
	state, ok := c.agents[agentID]
	if ok {
		state.rerun = false
		state.running = false
		clear(state.inFlight)
		cancel := state.cancel
		state.cancel = nil
		delete(c.agents, agentID)
		if cancel != nil {
			cancel()
		}
	}
	c.mu.Unlock()
}

// NotifyDeployComplete frees a concurrency slot for agentID when a deployment
// result arrives from the agent.
func (c *CatchUpCoordinator) NotifyDeployComplete(agentID, applicationID string) {
	if c == nil || agentID == "" {
		return
	}
	c.mu.Lock()
	if state, ok := c.agents[agentID]; ok {
		delete(state.inFlight, applicationID)
		select {
		case state.slotFree <- struct{}{}:
		default:
		}
		if !state.running && len(state.inFlight) == 0 {
			delete(c.agents, agentID)
		}
	}
	c.mu.Unlock()
}

// Stop cancels all active catch-up passes and waits for them to exit.
func (c *CatchUpCoordinator) Stop() {
	if c == nil {
		return
	}
	c.stopOnce.Do(func() {
		c.mu.Lock()
		c.stopped = true
		for id, state := range c.agents {
			state.rerun = false
			state.running = false
			clear(state.inFlight)
			if state.cancel != nil {
				state.cancel()
				state.cancel = nil
			}
			delete(c.agents, id)
		}
		c.mu.Unlock()
		c.cancel()
		c.wg.Wait()
	})
}

func (c *CatchUpCoordinator) runAgent(ctx context.Context, agentID string, state *catchUpAgentState) {
	defer func() {
		c.mu.Lock()
		if state.cancel != nil {
			state.cancel()
			state.cancel = nil
		}
		state.running = false
		if c.agents[agentID] == state && len(state.inFlight) == 0 {
			delete(c.agents, agentID)
		}
		c.mu.Unlock()
	}()

	for {
		c.processAgent(ctx, agentID, state)

		c.mu.Lock()
		if ctx.Err() != nil || c.stopped || !state.rerun {
			state.running = false
			if state.cancel != nil {
				state.cancel()
				state.cancel = nil
			}
			if c.agents[agentID] == state && len(state.inFlight) == 0 {
				delete(c.agents, agentID)
			}
			c.mu.Unlock()
			return
		}
		state.rerun = false
		c.mu.Unlock()
	}
}

func (c *CatchUpCoordinator) processAgent(ctx context.Context, agentID string, state *catchUpAgentState) {
	deployer := application_deployer.DefaultApplicationDeployer
	hub := c.hub()
	if deployer == nil || hub == nil || !hub.IsAgentReady(agentID) {
		return
	}

	queryCtx, cancelQuery := context.WithTimeout(ctx, 10*time.Second)
	// Recover any application that raced between Send and disconnect cleanup and
	// ended up Syncing with CatchUpPending=true but no pending deployment row.
	pendingApps := gorm.G[models.ApplicationDeployment](db.DB).
		Select("application_id").
		Where("status = ?", models.DeploymentPending)
	if _, err := gorm.G[models.Application](db.DB).
		Where("agent_id = ? AND catch_up_pending = ? AND sync_status = ? AND id NOT IN (?)",
			agentID, true, models.Syncing, pendingApps).
		Update(queryCtx, "sync_status", models.OutOfSync); err != nil && ctx.Err() == nil {
		c.log.Warn().Err(err).Str("agentId", agentID).Msg("catch-up: failed to recover orphaned syncing applications")
	}

	candidates, err := gorm.G[models.Application](db.DB).
		Select("id").
		Where("agent_id = ? AND catch_up_pending = ? AND sync_status <> ?",
			agentID, true, models.Syncing).
		Order("updated_at ASC, id ASC").
		Find(queryCtx)
	cancelQuery()
	if err != nil {
		if ctx.Err() == nil {
			c.log.Error().Err(err).Str("agentId", agentID).Msg("catch-up: failed to list pending applications")
		}
		return
	}

	dispatched := 0
	for i := range candidates {
		if ctx.Err() != nil || !hub.IsAgentReady(agentID) {
			return
		}
		if dispatched > 0 && c.dispatchDelay > 0 {
			if !waitForDuration(ctx, c.dispatchDelay) {
				return
			}
		}
		if !c.waitForSlot(ctx, agentID, state) {
			return
		}
		if !hub.IsAgentReady(agentID) {
			return
		}

		keepGoing, didDispatch := c.processCandidate(ctx, deployer, hub, agentID, state, candidates[i].Id)
		if !keepGoing {
			return
		}
		if didDispatch {
			dispatched++
		}
	}
}

func (c *CatchUpCoordinator) processCandidate(
	ctx context.Context,
	deployer application_deployer.ApplicationDeploymentManager,
	hub catchUpHub,
	agentID string,
	state *catchUpAgentState,
	applicationID string,
) (keepGoing, dispatched bool) {
	unlock := c.LockApplication(applicationID)
	defer unlock()

	app, ok := c.loadEligibleApplication(ctx, agentID, applicationID)
	if !ok {
		return true, false
	}

	requiresFiles, err := application_deployer.RequiresFileSync(ctx, app)
	if err != nil {
		c.log.Error().Err(err).Str("applicationId", app.Id).Msg("catch-up: failed to inspect deployment files")
		c.clearPendingForAgent(context.WithoutCancel(ctx), agentID, app.Id)
		return true, false
	}
	if requiresFiles && !hub.HasCapability(agentID, deployfiles.Capability) {
		msg := application_deployer.ErrAgentFileSyncUnsupported.Error()
		c.log.Warn().Str("applicationId", app.Id).Str("agentId", agentID).Msg("catch-up: waiting for agent upgrade to support additional files")
		c.setAgentScopedStatus(context.WithoutCancel(ctx), agentID, app.Id, models.Application{
			SyncStatus:    models.OutOfSync,
			LastSyncError: &msg,
		})
		return true, false
	}

	return c.dispatchCatchUp(ctx, deployer, agentID, state, app)
}

func (c *CatchUpCoordinator) loadEligibleApplication(ctx context.Context, agentID, applicationID string) (*models.Application, bool) {
	loadCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	app, err := gorm.G[models.Application](db.DB).
		Preload("Agent", nil).
		Where("id = ? AND agent_id = ? AND catch_up_pending = ? AND sync_status <> ?",
			applicationID, agentID, true, models.Syncing).
		First(loadCtx)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) && ctx.Err() == nil {
			c.log.Error().Err(err).Str("applicationId", applicationID).Msg("catch-up: failed to load application")
		}
		return nil, false
	}
	if app.ComposeFile.String() == "" {
		return nil, false
	}
	return &app, true
}

// dispatchCatchUp records the reconnect deployment event and dispatches the
// latest desired revision. It returns keepGoing=false if the agent disconnected
// again or its send buffer filled so the caller stops processing this pass.
func (c *CatchUpCoordinator) dispatchCatchUp(
	ctx context.Context,
	deployer application_deployer.ApplicationDeploymentManager,
	agentID string,
	state *catchUpAgentState,
	app *models.Application,
) (keepGoing, dispatched bool) {
	requestID := uuid.NewString()
	params := applicationevents.Params{
		ApplicationID: app.Id,
		RequestID:     &requestID,
		Type:          models.ApplicationEventDeployment,
		Source:        models.ApplicationEventSourceAgentReconnect,
	}
	if app.Commit != "" {
		commit := app.Commit
		params.CommitHash = &commit
	}
	if app.CommitMessage != "" {
		message := app.CommitMessage
		params.CommitMessage = &message
	}

	writeCtx, cancelWrite := applicationevents.WriteContext(ctx)
	if _, err := applicationevents.Start(writeCtx, params); err != nil {
		c.log.Error().Err(err).Str("applicationId", app.Id).Msg("catch-up: failed to record reconnect deployment event")
	}
	cancelWrite()

	c.markInFlight(state, app.Id)
	dispatchCtx, cancelDispatch := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	err := application_deployer.TriggerCatchUp(dispatchCtx, deployer, app, app.ComposeFile.String(), requestID)
	cancelDispatch()
	if err != nil {
		c.clearInFlight(state, app.Id)
		if errors.Is(err, deployments.ErrStaleSnapshot) {
			completeCtx, cancelComplete := applicationevents.WriteContext(ctx)
			_, _ = applicationevents.Complete(completeCtx, requestID, app.Id, models.ApplicationEventNoChange, nil)
			cancelComplete()
			return true, false
		}
		if errors.Is(err, application_deployer.ErrDeploymentDeferred) ||
			errors.Is(err, application_deployer.ErrAgentOffline) ||
			errors.Is(err, application_deployer.ErrSendBufferFull) {
			return false, false
		}
		if !errors.Is(err, application_deployer.ErrAgentFileSyncUnsupported) {
			c.clearPendingForAgent(context.WithoutCancel(ctx), agentID, app.Id)
		}
		c.log.Error().Err(err).Str("applicationId", app.Id).Msg("catch-up: failed to dispatch deployment")
		return true, false
	}
	return true, true
}

func (c *CatchUpCoordinator) setAgentScopedStatus(ctx context.Context, agentID, applicationID string, updates models.Application) {
	writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rows, err := gorm.G[models.Application](db.DB).
		Where("id = ? AND agent_id = ?", applicationID, agentID).
		Updates(writeCtx, updates)
	if err != nil {
		c.log.Error().Err(err).Str("applicationId", applicationID).Msg("catch-up: failed to update application status")
		return
	}
	if rows > 0 {
		sse.PublishUpdate(sse.TopicApplications.For(applicationID))
	}
}

func (c *CatchUpCoordinator) clearPendingForAgent(ctx context.Context, agentID, applicationID string) {
	writeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	rows, err := gorm.G[models.Application](db.DB).
		Where("id = ? AND agent_id = ?", applicationID, agentID).
		Select("CatchUpPending").
		Updates(writeCtx, models.Application{CatchUpPending: false})
	if err != nil {
		c.log.Error().Err(err).Str("applicationId", applicationID).Msg("catch-up: failed to clear pending catch-up flag")
		return
	}
	if rows > 0 {
		sse.PublishUpdate(sse.TopicApplications.For(applicationID))
	}
}

func (c *CatchUpCoordinator) markInFlight(state *catchUpAgentState, applicationID string) {
	c.mu.Lock()
	state.inFlight[applicationID] = struct{}{}
	c.mu.Unlock()
}

func (c *CatchUpCoordinator) clearInFlight(state *catchUpAgentState, applicationID string) {
	c.mu.Lock()
	delete(state.inFlight, applicationID)
	select {
	case state.slotFree <- struct{}{}:
	default:
	}
	c.mu.Unlock()
}

func (c *CatchUpCoordinator) waitForSlot(ctx context.Context, agentID string, state *catchUpAgentState) bool {
	if c.maxConcurrent <= 0 {
		return ctx.Err() == nil
	}
	deadline := time.NewTimer(c.slotTimeout)
	defer deadline.Stop()
	for {
		c.mu.Lock()
		inFlight := len(state.inFlight)
		c.mu.Unlock()
		if inFlight < c.maxConcurrent {
			return ctx.Err() == nil
		}
		select {
		case <-state.slotFree:
		case <-deadline.C:
			c.log.Warn().Str("agentId", agentID).Msg("catch-up: timed out waiting for an in-flight deployment slot")
			return ctx.Err() == nil
		case <-ctx.Done():
			return false
		}
	}
}

func waitForDuration(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
