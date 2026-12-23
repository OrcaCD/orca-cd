package websocket

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/releaseage"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/wscrypto"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog"
	"google.golang.org/protobuf/proto"
)

// DefaultHub is the package-level Hub instance, set during server initialisation.
var DefaultHub *Hub

const capabilityReportGrace = 10 * time.Second

type Client struct {
	Id          string
	hub         *Hub
	conn        *websocket.Conn
	Send        chan *messages.ServerMessage
	session     *wscrypto.Session
	remoteIP    string
	connectedAt time.Time

	closeOnce sync.Once
	closing   atomic.Bool

	// healthSynced holds the applications whose health history was synced on
	// this connection. Only the connection's message handler accesses it.
	healthSynced map[string]struct{}
	// reportedHealth holds the last healthReport of each application this
	// connection reported the health of. Only the message handler writes it.
	reportedHealth sync.Map
	// capabilities holds what the agent advertised in its last AgentInfo.
	capabilities atomic.Pointer[[]string]
	// dockerReady reports whether the agent's latest AgentInfo saw a reachable
	// Docker daemon.
	dockerReady atomic.Bool
}

func (c *Client) SetDockerReady(ready bool) {
	c.dockerReady.Store(ready)
}

func (c *Client) DockerReady() bool {
	return c.dockerReady.Load()
}

func (c *Client) effectiveHub() *Hub {
	if c.hub != nil {
		return c.hub
	}
	return DefaultHub
}

// healthReport is the last health a connection reported for an application.
type healthReport struct {
	health models.HealthStatus
	at     time.Time
	// failingSince is when the reports started failing, while they do.
	failingSince time.Time
}

func (c *Client) recordHealthReport(applicationID string, health models.HealthStatus, now time.Time) {
	report := healthReport{health: health, at: now}
	if isFailingHealth(health) {
		report.failingSince = now
		if previous, ok := c.reportedHealth.Load(applicationID); ok && isFailingHealth(previous.(healthReport).health) {
			report.failingSince = previous.(healthReport).failingSince
		}
	}
	c.reportedHealth.Store(applicationID, report)
}

func (c *Client) healthHistorySynced(applicationID string) bool {
	_, synced := c.healthSynced[applicationID]
	return synced
}

func (c *Client) markHealthHistorySynced(applicationID string) {
	if c.healthSynced == nil {
		c.healthSynced = make(map[string]struct{})
	}
	c.healthSynced[applicationID] = struct{}{}
}

// Close signals the WritePump to stop.
func (c *Client) Close() {
	c.closing.Store(true)
	c.closeOnce.Do(func() {
		close(c.Send)
	})
}

type HubStats struct {
	ConnectedAgents          int
	LogStreams               int
	StatsStreams             int
	MaxStreamsPerAgent       int
	BusiestAgentStreams      int
	PendingDeletes           int
	PendingEnvLists          int
	PendingEnvUpdates        int
	PendingContainerLists    int
	PendingContainerInspects int
	DroppedMessages          int64
}

type Hub struct {
	mu      sync.RWMutex
	clients map[string]*Client
	log     *zerolog.Logger

	deleteMu       sync.Mutex
	pendingDeletes map[string]pendingDelete

	requestMu         sync.Mutex
	pendingEnvLists   map[string]pendingRequest[*messages.EnvListResult]
	pendingEnvUpdates map[string]pendingRequest[*messages.EnvUpdateResult]

	pendingContainerLists    map[string]pendingRequest[*messages.ContainerListResult]
	pendingContainerInspects map[string]pendingRequest[*messages.ContainerInspectResult]

	pendingServiceActions map[string]pendingRequest[*messages.ServiceActionResult]

	streamMu sync.Mutex
	streams  map[string]*streamEntry

	presence        *agentPresenceNotifier
	droppedMessages atomic.Int64

	workerMu sync.Mutex
	worker   *Worker

	callbacksMu         sync.RWMutex
	onAgentReady        func(agentID string)
	onAgentDisconnected func(agentID string)
	onDeployComplete    func(agentID, applicationID string)
}

func (h *Hub) SetOnAgentReady(fn func(agentID string)) {
	h.callbacksMu.Lock()
	h.onAgentReady = fn
	h.callbacksMu.Unlock()
}

func (h *Hub) SetOnAgentDisconnected(fn func(agentID string)) {
	h.callbacksMu.Lock()
	h.onAgentDisconnected = fn
	h.callbacksMu.Unlock()
}

func (h *Hub) SetOnDeployComplete(fn func(agentID, applicationID string)) {
	h.callbacksMu.Lock()
	h.onDeployComplete = fn
	h.callbacksMu.Unlock()
}

func (h *Hub) notifyAgentReady(agentID string) {
	h.callbacksMu.RLock()
	fn := h.onAgentReady
	h.callbacksMu.RUnlock()
	if fn != nil {
		fn(agentID)
	}
}

func (h *Hub) notifyAgentDisconnected(agentID string) {
	h.callbacksMu.RLock()
	fn := h.onAgentDisconnected
	h.callbacksMu.RUnlock()
	if fn != nil {
		fn(agentID)
	}
}

func (h *Hub) notifyDeployComplete(agentID, applicationID string) {
	h.callbacksMu.RLock()
	fn := h.onDeployComplete
	h.callbacksMu.RUnlock()
	if fn != nil {
		fn(agentID, applicationID)
	}
}

// IsAgentReady reports whether agentID is connected and has reported a
// reachable Docker daemon via AgentInfo.
func (h *Hub) IsAgentReady(agentID string) bool {
	c, ok := h.GetClient(agentID)
	return ok && c.DockerReady()
}

func NewHub(log *zerolog.Logger) *Hub {
	return &Hub{
		clients:        make(map[string]*Client),
		log:            log,
		pendingDeletes: make(map[string]pendingDelete),

		pendingEnvLists:   make(map[string]pendingRequest[*messages.EnvListResult]),
		pendingEnvUpdates: make(map[string]pendingRequest[*messages.EnvUpdateResult]),

		pendingContainerLists:    make(map[string]pendingRequest[*messages.ContainerListResult]),
		pendingContainerInspects: make(map[string]pendingRequest[*messages.ContainerInspectResult]),

		pendingServiceActions: make(map[string]pendingRequest[*messages.ServiceActionResult]),

		streams: make(map[string]*streamEntry),
		presence: newAgentPresenceNotifier(agentOfflineDelay, func(agentId string, event models.NotificationEvent) {
			notifyAgentPresence(agentId, event, log)
		}),
	}
}

// Stats returns a point-in-time snapshot of active WebSocket connections,
// multiplexed streams, pending RPC requests, and dropped outbound messages.
func (h *Hub) Stats() HubStats {
	stats := HubStats{
		MaxStreamsPerAgent: maxStreamsPerAgent,
	}
	if h == nil {
		return stats
	}

	h.mu.RLock()
	for _, c := range h.clients {
		if !c.closing.Load() {
			stats.ConnectedAgents++
		}
	}
	h.mu.RUnlock()

	h.streamMu.Lock()
	perAgent := make(map[string]int)
	for _, entry := range h.streams {
		switch entry.kind {
		case streamKindLogs:
			stats.LogStreams++
		case streamKindStats:
			stats.StatsStreams++
		}
		perAgent[entry.agentID]++
		if perAgent[entry.agentID] > stats.BusiestAgentStreams {
			stats.BusiestAgentStreams = perAgent[entry.agentID]
		}
	}
	h.streamMu.Unlock()

	h.deleteMu.Lock()
	stats.PendingDeletes = len(h.pendingDeletes)
	h.deleteMu.Unlock()

	h.requestMu.Lock()
	stats.PendingEnvLists = len(h.pendingEnvLists)
	stats.PendingEnvUpdates = len(h.pendingEnvUpdates)
	stats.PendingContainerLists = len(h.pendingContainerLists)
	stats.PendingContainerInspects = len(h.pendingContainerInspects)
	h.requestMu.Unlock()

	stats.DroppedMessages = h.droppedMessages.Load()
	return stats
}

// ConnectedAgentsMissingCapability returns sorted IDs of connected agents that
// have not advertised the given capability. Newly connected agents that have not
// sent AgentInfo yet are skipped for a short grace period to avoid false positives
// during reconnects.
func (h *Hub) ConnectedAgentsMissingCapability(capability string) []string {
	if h == nil {
		return nil
	}
	now := time.Now()
	h.mu.RLock()
	var missing []string
	for id, c := range h.clients {
		if c.closing.Load() {
			continue
		}
		if c.capabilities.Load() == nil && now.Sub(c.connectedAt) < capabilityReportGrace {
			continue
		}
		if !c.hasCapability(capability) {
			missing = append(missing, id)
		}
	}
	h.mu.RUnlock()
	slices.Sort(missing)
	return missing
}

// SetWorker attaches the periodic ping worker so Shutdown stops it cleanly.
func (h *Hub) SetWorker(w *Worker) {
	h.workerMu.Lock()
	prev := h.worker
	h.worker = w
	h.workerMu.Unlock()
	if prev != nil && prev != w {
		prev.Stop()
	}
}

// Shutdown prepares the hub for process exit. Connections dropping during
// shutdown are not agent outages, so no offline notifications are sent for them.
func (h *Hub) Shutdown() {
	h.presence.Stop()
	h.workerMu.Lock()
	w := h.worker
	h.worker = nil
	h.workerMu.Unlock()
	if w != nil {
		w.Stop()
	}
}

func (h *Hub) Register(id string, conn *websocket.Conn) (*Client, error) {
	return h.RegisterFrom(id, conn, "")
}

func (h *Hub) RegisterFrom(id string, conn *websocket.Conn, remoteIP string) (*Client, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, exists := h.clients[id]; exists {
		return nil, fmt.Errorf("client Id %s already registered", id)
	}
	c := &Client{
		Id:          id,
		hub:         h,
		conn:        conn,
		Send:        make(chan *messages.ServerMessage, 64),
		remoteIP:    remoteIP,
		connectedAt: time.Now(),
	}
	h.clients[id] = c
	h.log.Debug().Str("client", id).Msg("Client registered")
	return c, nil
}

func (h *Hub) Unregister(id string) {
	h.mu.Lock()
	delete(h.clients, id)
	h.mu.Unlock()
	h.log.Debug().Str("client", id).Msg("Client unregistered")
}

// BeginDisconnect makes a client unavailable while retaining its registration.
// Keeping the registration reserved prevents a reconnect from publishing fresh
// state before the old connection's database cleanup has finished.
func (h *Hub) BeginDisconnect(c *Client) {
	h.mu.Lock()
	// Close while holding the hub lock so Send/Broadcast cannot race with the
	// channel close. This is unconditional: even a stale or already unregistered
	// client must have its socket torn down immediately.
	c.Close()
	h.mu.Unlock()

	// Closing Send stops the writer; closing the socket also unblocks the reader
	// immediately and prevents queued commands from being drained to a session
	// whose results can no longer be processed.
	if c.conn != nil {
		_ = c.conn.Close()
	}
}

// FinishDisconnect releases the registration reserved by BeginDisconnect.
func (h *Hub) FinishDisconnect(c *Client) {
	h.mu.Lock()
	if registered, ok := h.clients[c.Id]; ok && registered == c {
		delete(h.clients, c.Id)
	}
	h.mu.Unlock()
	h.abortPendingRequests(c)
	h.abortStreams(c)
	h.log.Debug().Str("client", c.Id).Msg("Client unregistered")
}

func (c *Client) RemoteIP() string {
	return c.remoteIP
}

func (h *Hub) GetClient(id string) (*Client, bool) {
	h.mu.RLock()
	c, ok := h.clients[id]
	if ok && c.closing.Load() {
		ok = false
		c = nil
	}
	h.mu.RUnlock()
	return c, ok
}

// lastHealthReport returns the health the agent's current connection last
// reported for the application. Without one, its stored health may be stale.
func (h *Hub) lastHealthReport(agentID, applicationID string) (healthReport, bool) {
	h.mu.RLock()
	c, ok := h.clients[agentID]
	h.mu.RUnlock()
	if !ok || c.closing.Load() {
		return healthReport{}, false
	}
	report, ok := c.reportedHealth.Load(applicationID)
	if !ok {
		return healthReport{}, false
	}
	return report.(healthReport), true
}

// IsRegistered reports whether an ID is reserved by an active or closing
// client. It allows duplicate reconnects to be rejected before the expensive
// WebSocket and key-exchange handshakes.
func (h *Hub) IsRegistered(id string) bool {
	h.mu.RLock()
	_, ok := h.clients[id]
	h.mu.RUnlock()
	return ok
}

// Send returns false if the client doesn't exist or the buffer is full.
func (h *Hub) Send(id string, msg *messages.ServerMessage) bool {
	return h.send(id, msg, nil)
}

// SendWithCapability checks support on the same connection it sends to.
func (h *Hub) SendWithCapability(id string, msg *messages.ServerMessage, capability string) (sent, unsupported bool) {
	sent = h.sendToClient(id, msg, func(c *Client) bool {
		unsupported = !c.hasCapability(capability)
		return !unsupported
	})
	return sent, unsupported
}

// SendStatus sends msg to agent id, optionally requiring capability, and
// distinguishes a disconnected agent from a full outbound send buffer.
func (h *Hub) SendStatus(id string, msg *messages.ServerMessage, capability string) (sent, offline, unsupported bool) {
	h.mu.RLock()
	c, ok := h.clients[id]
	defer h.mu.RUnlock()
	if !ok || c.closing.Load() {
		return false, true, false
	}
	if capability != "" && !c.hasCapability(capability) {
		return false, false, true
	}
	select {
	case c.Send <- msg:
		return true, false, false
	default:
		h.droppedMessages.Add(1)
		h.log.Warn().Str("client", id).Msg("Client send buffer full, dropping message")
		return false, false, false
	}
}

// send registers pending requests with the target client before queueing.
func (h *Hub) send(id string, msg *messages.ServerMessage, beforeSend func(*Client)) bool {
	return h.sendToClient(id, msg, func(c *Client) bool {
		if beforeSend != nil {
			beforeSend(c)
		}
		return true
	})
}

func (h *Hub) sendToClient(id string, msg *messages.ServerMessage, canSend func(*Client) bool) bool {
	h.mu.RLock()
	c, ok := h.clients[id]
	defer h.mu.RUnlock()
	if !ok || c.closing.Load() {
		return false
	}
	if !canSend(c) {
		return false
	}
	select {
	case c.Send <- msg:
		return true
	default:
		h.droppedMessages.Add(1)
		h.log.Warn().Str("client", id).Msg("Client send buffer full, dropping message")
		return false
	}
}

func (h *Hub) Broadcast(msg *messages.ServerMessage) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.clients {
		if c.closing.Load() {
			continue
		}
		select {
		case c.Send <- msg:
		default:
			h.droppedMessages.Add(1)
			h.log.Warn().Str("client", c.Id).Msg("Client send buffer full, dropping message")
		}
	}
}

// SendAgentSettings builds an AgentSettings message from the given applications
// and sends it to the specified agent. Returns false if the settings can't be
// determined, the agent is not connected or the send buffer is full. The agent
// then keeps the settings it has, rather than run without the release age or
// delete images a rollback needs.
func (h *Hub) SendAgentSettings(ctx context.Context, agentID string, apps []models.Application) bool {
	retentions, err := deployments.ImageRetentions(ctx, apps)
	if err != nil {
		h.log.Error().Err(err).Str("agent_id", agentID).Msg("failed to determine images to keep for rollbacks")
		return false
	}
	global, err := releaseage.Global(ctx)
	if err != nil {
		h.log.Error().Err(err).Str("agent_id", agentID).Msg("failed to load the global release age settings")
		return false
	}
	selective := h.HasCapability(agentID, CapabilitySelectiveImageUpdates)
	pollSettings := make([]*messages.ImagePollSettings, 0, len(apps))
	for i := range apps {
		// A rolled back application runs pinned images until it is deployed again.
		enabled := apps[i].ImagePollEnabled && apps[i].RolledBackAt == nil
		// An agent without selective image updates would also update the
		// services whose automatic updates are off. Its AgentInfo sends the
		// settings again once it advertised the capability.
		if enabled && len(apps[i].AutoUpdateDisabledServices) > 0 && !selective {
			enabled = false
			h.log.Warn().Str("agent_id", agentID).Str("application_id", apps[i].Id).
				Msg("image polling of the application is paused until its agent supports services without automatic image updates")
		}
		pollSettings = append(pollSettings, &messages.ImagePollSettings{
			ApplicationId:   apps[i].Id,
			ApplicationName: apps[i].Name.String(),
			Enabled:         enabled,
			IntervalSeconds: apps[i].ImagePollIntervalSeconds,
			DeleteOldImages: apps[i].DeleteOldImages,
			ImageRetention:  retentions[apps[i].Id],
			ReleaseAge:      releaseage.Policy(&apps[i], global),
		})
	}
	return h.Send(agentID, &messages.ServerMessage{
		Payload: &messages.ServerMessage_AgentSettings{
			AgentSettings: &messages.AgentSettings{
				ImagePollSettings: pollSettings,
			},
		},
	})
}

const writeWait = 10 * time.Second

// WritePump must be run in a goroutine. It exits when the client's Send channel is closed.
func (h *Hub) WritePump(c *Client, log *zerolog.Logger) {
	defer func() {
		// BeginDisconnect usually closed the socket already.
		if closeErr := c.conn.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
			log.Error().Err(closeErr).Msg("failed to close WebSocket connection")
		}
	}()

	for msg := range c.Send {
		if c.closing.Load() {
			return
		}
		allowedUnencrypted := wscrypto.AllowedUnencrypted(msg)

		// Refuse to send sensitive messages before the handshake is complete.
		if c.session == nil && !allowedUnencrypted {
			log.Error().Str("client", c.Id).Msg("dropping message: session not established")
			continue
		}

		outMsg := msg

		if !allowedUnencrypted {
			env, err := c.session.Encrypt(msg)
			if err != nil {
				log.Error().Err(err).Msg("encrypt error")
				continue
			}
			outMsg = &messages.ServerMessage{
				Payload: &messages.ServerMessage_EncryptedPayload{
					EncryptedPayload: env,
				},
			}
		}

		data, err := proto.Marshal(outMsg)
		if err != nil {
			log.Error().Err(err).Msg("Marshal error")
			continue
		}
		if c.closing.Load() {
			return
		}
		if err := c.conn.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
			log.Error().Err(err).Msg("failed to set write deadline")
			return
		}
		if err := c.conn.WriteMessage(websocket.BinaryMessage, data); err != nil {
			log.Error().Err(err).Msg("Write error")
			return
		}
	}
}
