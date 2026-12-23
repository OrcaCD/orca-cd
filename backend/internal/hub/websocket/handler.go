package websocket

import (
	"context"
	"crypto/ed25519"
	"crypto/mldsa"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/healthhistory"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/seclog"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/iplist"
	"github.com/OrcaCD/orca-cd/internal/shared/wscrypto"
	"github.com/OrcaCD/orca-cd/internal/shared/wsreject"
	"github.com/OrcaCD/orca-cd/internal/version"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
)

// WSConn is an interface for WebSocket connections, allowing for testing.
type WSConn interface {
	ReadMessage() (messageType int, data []byte, err error)
	WriteMessage(messageType int, data []byte) error
	SetReadDeadline(t time.Time) error
	SetWriteDeadline(t time.Time) error
	Close() error
}

const pongWait = 90 * time.Second // must be greater than the worker ping interval (60s)
const handshakeTimeout = 15 * time.Second
const clientMessageQueueSize = 32
const clientMessageDrainTimeout = 10 * time.Second

const interruptedDisconnectMessage = "agent disconnected before the deployment result was received; queued for automatic catch-up on reconnect"

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
}

func WsHandler(h *Hub, log *zerolog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		authToken := c.GetHeader("Authorization")
		if authToken == "" {
			seclog.Warn(c, seclog.AgentAuthFailed, "reason", "missing_token")
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}

		claims, err := auth.ValidateAgentToken(authToken)
		if err != nil {
			seclog.Warn(c, seclog.AgentAuthFailed, "reason", "invalid_token")
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}

		agent, err := gorm.G[models.Agent](db.DB).Where("id = ?", claims.Subject).First(c.Request.Context())

		if err != nil {
			if err == gorm.ErrRecordNotFound {
				seclog.Warn(c, seclog.AgentAuthFailed, "reason", "unknown_agent", "agent_id", claims.Subject)
				c.AbortWithStatus(http.StatusUnauthorized)
				return
			}
			log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Database error")
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}

		if agent.KeyId.String() != claims.KeyId {
			seclog.Warn(c, seclog.AgentAuthFailed, "reason", "revoked_token", "agent_id", claims.Subject)
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		clientIP := c.ClientIP()
		if !iplist.Allows(agent.AllowedIPs, clientIP) {
			seclog.Warn(c, seclog.AgentAuthFailed, "reason", "ip_not_allowed", "agent_id", claims.Subject)
			if agent.LastIP != clientIP {
				if _, err := gorm.G[models.Agent](db.DB).Where("id = ?", claims.Subject).Update(c.Request.Context(), "last_ip", clientIP); err != nil {
					log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Failed to update last IP")
				} else {
					sse.PublishUpdate(sse.TopicAgents.For(claims.Subject))
				}
			}
			c.Header(wsreject.Header, wsreject.IPNotAllowed)
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		if h.IsRegistered(claims.Subject) {
			c.Header(wsreject.Header, wsreject.AlreadyConnected)
			c.AbortWithStatus(http.StatusConflict)
			return
		}

		agentSigningPubKey, err := decodeAgentSigningPublicKey(agent.SigningPublicKey)
		if err != nil {
			log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Invalid agent signing public key; re-issue the agent token")
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}

		agentMLDSAPubKey, err := decodeAgentMLDSAPublicKey(agent.SigningMLDSAPublicKey)
		if err != nil {
			log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Invalid agent ML-DSA public key, re-issue the agent token")
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}

		conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			log.Error().Err(err).Msg("Upgrade error")
			return
		}

		conn.SetReadLimit(20 << 20) // 20MB max message size to prevent DoS with large messages

		session, err := performHandshake(conn, claims.Subject, agentSigningPubKey, agentMLDSAPubKey, log)
		if err != nil {
			seclog.Warn(c, seclog.AgentAuthFailed, "reason", "handshake_failed", "agent_id", claims.Subject)
			log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Handshake failed")
			err = conn.Close()
			if err != nil {
				log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Failed to close connection after handshake failure")
			}
			return
		}

		if err := conn.SetReadDeadline(time.Now().Add(pongWait)); err != nil {
			log.Error().Err(err).Msg("Failed to set read deadline")
			err = conn.Close()
			if err != nil {
				log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Failed to close connection after read deadline error")
			}
			return
		}

		client, err := h.RegisterFrom(claims.Subject, conn, clientIP)
		if err != nil {
			log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Failed to register client")
			err = conn.Close()
			if err != nil {
				log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Failed to close connection after registration failure")
			}
			return
		}
		// Token rotation can happen while the key exchange is in flight, before
		// this client is visible to the route that closes registered sessions.
		// Revalidate after registration so a revoked token cannot win that race.
		registeredAgent, verifyErr := gorm.G[models.Agent](db.DB).
			Where("id = ?", claims.Subject).
			First(c.Request.Context())
		if verifyErr != nil || registeredAgent.KeyId.String() != claims.KeyId || !iplist.Allows(registeredAgent.AllowedIPs, clientIP) {
			if verifyErr != nil {
				log.Error().Err(verifyErr).Str("agent_id", claims.Subject).Msg("Failed to revalidate agent after handshake")
			} else {
				log.Warn().Str("agent_id", claims.Subject).Msg("Rejecting connection with revoked token or disallowed IP")
			}
			h.BeginDisconnect(client)
			h.FinishDisconnect(client)
			return
		}
		client.session = session
		messageQueue := make(chan *messages.ClientMessage, clientMessageQueueSize)
		messageHandlerCtx, cancelMessageHandler := context.WithCancel(context.Background())
		messageHandlerDone := make(chan struct{})
		go func() {
			defer close(messageHandlerDone)
			for msg := range messageQueue {
				if messageHandlerCtx.Err() != nil {
					return
				}
				handleClientMessage(messageHandlerCtx, client, msg, log)
			}
		}()
		defer func() {
			// Reserve the registration until cleanup finishes. Otherwise a new
			// session can report fresh state that this old session then overwrites.
			h.BeginDisconnect(client)
			defer h.FinishDisconnect(client)
			close(messageQueue)
			drainTimer := time.NewTimer(clientMessageDrainTimeout)
			defer drainTimer.Stop()
			select {
			case <-messageHandlerDone:
			case <-drainTimer.C:
				log.Warn().Str("client", claims.Subject).Msg("client message drain timed out, cancelling pending messages")
				cancelMessageHandler()
				<-messageHandlerDone
			}
			cancelMessageHandler()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, err := gorm.G[models.Agent](db.DB).Where("id = ?", claims.Subject).Update(ctx, "status", models.AgentStatusOffline)
			if err != nil {
				log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Failed to update status to offline")
			}
			_, applicationErr := gorm.G[models.Application](db.DB).Where("agent_id = ?", claims.Subject).Update(ctx, "health_status", models.UnknownHealth)
			if applicationErr != nil {
				log.Error().Err(applicationErr).Str("agent_id", claims.Subject).Msg("Failed to update application status to offline")
			}
			if historyErr := healthhistory.RecordAgentOffline(ctx, claims.Subject, time.Now()); historyErr != nil {
				log.Error().Err(historyErr).Str("agent_id", claims.Subject).Msg("Failed to record application health history for offline agent")
			}
			h.notifyAgentDisconnected(claims.Subject)
			// Fail any deploy still in progress: the agent that owned it is gone, so
			// no result will arrive and the app would otherwise spin in syncing.
			_, syncErr := gorm.G[models.Application](db.DB).
				Where("agent_id = ? AND sync_status = ?", claims.Subject, models.Syncing).
				Update(ctx, "sync_status", models.OutOfSync)
			if syncErr != nil {
				log.Error().Err(syncErr).Str("agent_id", claims.Subject).Msg("Failed to reset applications stuck in syncing status")
			}
			if _, pendingErr := deployments.InterruptPendingForAgent(ctx, claims.Subject, interruptedDisconnectMessage); pendingErr != nil {
				log.Error().Err(pendingErr).Str("agent_id", claims.Subject).Msg("Failed to preserve pending deployments for catch-up after disconnect")
				if discardErr := deployments.DiscardPendingForAgent(ctx, claims.Subject); discardErr != nil {
					log.Error().Err(discardErr).Str("agent_id", claims.Subject).Msg("Failed to discard pending deployments after disconnect")
				}
			}
			failRunningDeploymentEventsForAgent(ctx, claims.Subject, log)
			h.presence.Disconnected(claims.Subject)
			sse.PublishUpdate(sse.TopicAgents.For(claims.Subject), sse.TopicApplications)
		}()

		connectedAt := time.Now()
		_, err = gorm.G[models.Agent](db.DB).
			Where("id = ?", claims.Subject).
			Select("Status", "LastSeen", "LastIP").
			Updates(c.Request.Context(), models.Agent{Status: models.AgentStatusOnline, LastSeen: &connectedAt, LastIP: clientIP})
		if err != nil {
			log.Error().Err(err).Str("agent_id", claims.Subject).Msg("Failed to update status to online")
		}
		h.presence.Connected(claims.Subject)
		sse.PublishUpdate(sse.TopicAgents.For(claims.Subject), sse.TopicApplications)

		go h.WritePump(client, log)

		// Send current poll settings so the agent can start polling immediately,
		// without waiting for a future settings update or a manual trigger.
		h.refreshAgentSettings(c.Request.Context(), claims.Subject, log)

		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				log.Debug().Err(err).Str("client", claims.Subject).Msg("Client disconnected")
				return
			}
			if err := conn.SetReadDeadline(time.Now().Add(pongWait)); err != nil {
				log.Error().Err(err).Str("client", claims.Subject).Msg("Failed to reset read deadline")
				return
			}

			msg := &messages.ClientMessage{}
			if err := proto.Unmarshal(data, msg); err != nil {
				log.Error().Err(err).Str("client", claims.Subject).Msg("Unmarshal error")
				continue
			}

			select {
			case messageQueue <- msg:
				continue
			default:
				log.Error().Str("client", claims.Subject).Msg("client message queue full, disconnecting")
				return
			}
		}
	}
}

func handleClientMessage(ctx context.Context, client *Client, msg *messages.ClientMessage, log *zerolog.Logger) {
	_, isEncrypted := msg.Payload.(*messages.ClientMessage_EncryptedPayload)
	if !isEncrypted && !wscrypto.AllowedUnencrypted(msg) {
		log.Warn().Str("client", client.Id).Msgf("dropping unencrypted message of type %T", msg.Payload)
		return
	}

	// Unwrap at most one layer of encryption to prevent a malicious client from
	// crafting a chain of nested EncryptedPayloads that causes unbounded recursion.
	if p, ok := msg.Payload.(*messages.ClientMessage_EncryptedPayload); ok {
		inner := &messages.ClientMessage{}
		if err := client.session.Decrypt(p.EncryptedPayload, inner); err != nil {
			log.Error().Err(err).Str("client", client.Id).Msg("Failed to decrypt message")
			return
		}
		if _, stillEncrypted := inner.Payload.(*messages.ClientMessage_EncryptedPayload); stillEncrypted {
			log.Warn().Str("client", client.Id).Msg("Dropping doubly-encrypted message")
			return
		}
		msg = inner
	}
	switch p := msg.Payload.(type) {
	case *messages.ClientMessage_Pong:
		log.Debug().Str("client", client.Id).Msgf("Pong received, timestamp: %d", p.Pong.Timestamp)
		requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, err := gorm.G[models.Agent](db.DB).Where("id = ?", client.Id).Update(requestCtx, "last_seen", time.Now())
		if err != nil {
			log.Error().Err(err).Str("client", client.Id).Msg("Failed to update last_seen")
		}
	case *messages.ClientMessage_DeployResult:
		if handleDeployResult(ctx, client.Id, p.DeployResult, log) {
			if hub := client.effectiveHub(); hub != nil {
				hub.notifyDeployComplete(client.Id, p.DeployResult.ApplicationId)
			}
		}
	case *messages.ClientMessage_DeleteResult:
		if DefaultHub == nil || !DefaultHub.ResolveDeleteResult(client.Id, p.DeleteResult) {
			log.Warn().Str("client", client.Id).Str("request_id", p.DeleteResult.RequestId).Msg("received delete result for unknown request")
		}
	case *messages.ClientMessage_EnvListResult:
		if DefaultHub == nil || !DefaultHub.ResolveEnvListResult(client.Id, p.EnvListResult) {
			log.Warn().Str("client", client.Id).Str("request_id", p.EnvListResult.RequestId).Msg("received env list result for unknown request")
		}
	case *messages.ClientMessage_EnvUpdateResult:
		if DefaultHub == nil || !DefaultHub.ResolveEnvUpdateResult(client.Id, p.EnvUpdateResult) {
			log.Warn().Str("client", client.Id).Str("request_id", p.EnvUpdateResult.RequestId).Msg("received env update result for unknown request")
		}
	case *messages.ClientMessage_ContainerListResult:
		if DefaultHub == nil || !DefaultHub.ResolveContainerListResult(client.Id, p.ContainerListResult) {
			log.Warn().Str("client", client.Id).Str("request_id", p.ContainerListResult.RequestId).Msg("received container list result for unknown request")
		}
	case *messages.ClientMessage_ContainerInspectResult:
		if DefaultHub == nil || !DefaultHub.ResolveContainerInspectResult(client.Id, p.ContainerInspectResult) {
			log.Warn().Str("client", client.Id).Str("request_id", p.ContainerInspectResult.RequestId).Msg("received container inspect result for unknown request")
		}
	case *messages.ClientMessage_ServiceActionResult:
		if DefaultHub == nil || !DefaultHub.ResolveServiceActionResult(client.Id, p.ServiceActionResult) {
			log.Warn().Str("client", client.Id).Str("request_id", p.ServiceActionResult.RequestId).Msg("received service action result for unknown request")
		}
	case *messages.ClientMessage_StreamStarted:
		if DefaultHub == nil || !DefaultHub.ResolveStreamStarted(client, p.StreamStarted) {
			log.Debug().Str("client", client.Id).Msg("received stream ack for unknown stream")
		}
	case *messages.ClientMessage_ContainerLogsChunk:
		if DefaultHub == nil || !DefaultHub.DeliverLogs(client, p.ContainerLogsChunk) {
			log.Debug().Str("client", client.Id).Msg("dropped log chunk")
		}
	case *messages.ClientMessage_ContainerStatsSample:
		if DefaultHub == nil || !DefaultHub.DeliverStats(client, p.ContainerStatsSample) {
			log.Debug().Str("client", client.Id).Msg("dropped stats sample")
		}
	case *messages.ClientMessage_StreamEnd:
		if DefaultHub == nil || !DefaultHub.DeliverStreamEnd(client, p.StreamEnd) {
			log.Debug().Str("client", client.Id).Msg("received end for unknown stream")
		}
	case *messages.ClientMessage_PullImagesResult:
		handlePullImagesResult(ctx, client, p.PullImagesResult, log)
	case *messages.ClientMessage_ImageUpdatesReport:
		handleImageUpdatesReport(ctx, client, p.ImageUpdatesReport, log)
	case *messages.ClientMessage_ApplicationStatusReport:
		handleApplicationStatusReport(ctx, client, p.ApplicationStatusReport, log)
	case *messages.ClientMessage_AgentInfo:
		handleAgentInfo(ctx, client, p.AgentInfo, log)
	case *messages.ClientMessage_AgentUpdateStatus:
		handleAgentUpdateStatus(ctx, client, p.AgentUpdateStatus, log)
	default:
		log.Warn().Str("client", client.Id).Msg("Unknown message type received")
	}
}

// handleApplicationStatusReport applies the health an agent reports for its
// applications. Updates are scoped to the reporting agent so an agent can only
// affect its own applications.
func handleApplicationStatusReport(parent context.Context, client *Client, report *messages.ApplicationStatusReport, log *zerolog.Logger) {
	if report == nil || len(report.Statuses) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	topics := make([]sse.Topic, 0, len(report.Statuses))
	defer func() { sse.PublishUpdate(topics...) }()

	for _, status := range report.Statuses {
		if ctx.Err() != nil {
			return
		}
		if status == nil {
			continue
		}
		health := reportedApplicationHealth(status)
		event, changed, err := applyReportedHealth(ctx, client.Id, status.ApplicationId, health)
		if err != nil {
			log.Error().Err(err).
				Str("agent_id", client.Id).
				Str("applicationId", status.ApplicationId).
				Msg("failed to update application health from status report")
			continue
		}
		topics = append(topics, sse.TopicApplications.For(status.ApplicationId))
		if err := recordHealthHistory(ctx, client, status, health, changed); err != nil {
			log.Error().Err(err).
				Str("agent_id", client.Id).
				Str("applicationId", status.ApplicationId).
				Msg("failed to record application health history")
		}
		if event != "" {
			notifyHealthChange(ctx, status.ApplicationId, event, health, log)
		}
		client.recordHealthReport(status.ApplicationId, health, time.Now())
	}
}

// maxReportedVersionLength bounds agent-reported version strings before they
// are persisted and rendered. It leaves room for `git describe` builds such as
// "v0.10.0-rc.1-123-gabcdef1-dirty" and distro Docker versions.
const maxReportedVersionLength = 64

// handleAgentInfo stores the agent and Docker versions reported by the agent
// and flags the agent as erroneous while it cannot reach its Docker daemon.
func handleAgentInfo(parent context.Context, client *Client, info *messages.AgentInfo, log *zerolog.Logger) {
	if info == nil {
		return
	}
	client.SetCapabilities(info.Capabilities)
	client.SetDockerReady(!info.DockerUnreachable)

	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	// The settings sent on connect paused image polling of the applications
	// with services without automatic updates, as the capabilities weren't
	// known yet.
	if client.hasCapability(CapabilitySelectiveImageUpdates) {
		resendSettingsForDisabledAutoUpdates(ctx, client.Id, log)
	}

	agentVersion := sanitizeReportedVersion(info.Version)
	dockerVersion := sanitizeReportedVersion(info.DockerVersion)
	status := models.AgentStatusOnline
	if info.DockerUnreachable {
		status = models.AgentStatusError
	}

	imageRef, blocker := reportedInstallation(info.Installation)
	if _, err := gorm.G[models.Agent](db.DB).
		Where("id = ?", client.Id).
		Select("Version", "DockerVersion", "Status", "ImageRef", "UpdateBlocker").
		Updates(ctx, models.Agent{
			Version:       agentVersion,
			DockerVersion: dockerVersion,
			Status:        status,
			ImageRef:      imageRef,
			UpdateBlocker: blocker,
		}); err != nil {
		log.Error().Err(err).Str("agent_id", client.Id).Msg("Failed to store agent info")
		if !info.DockerUnreachable {
			if hub := client.effectiveHub(); hub != nil {
				hub.notifyAgentReady(client.Id)
			}
		}
		return
	}

	completeAgentUpdate(ctx, client.Id, agentVersion, log)

	agentLog := log.With().
		Str("agent_id", client.Id).
		Str("agent_version", agentVersion).
		Str("hub_version", version.Version).
		Str("docker_version", dockerVersion).
		Logger()
	switch version.CheckAgentCompatibility(version.Version, agentVersion) {
	case version.AgentIncompatible:
		agentLog.Warn().Str("min_agent_version", version.MinAgentVersion).
			Msg("Agent is incompatible with this hub version, please update the agent")
	case version.AgentOutdated:
		agentLog.Info().Msg("Agent is outdated, please update the agent")
	default:
		agentLog.Debug().Msg("Agent info received")
	}
	if info.DockerUnreachable {
		agentLog.Warn().Msg("Agent cannot reach its Docker daemon")
	}

	sse.PublishUpdate(sse.TopicAgents.For(client.Id), sse.TopicApplications)
	if !info.DockerUnreachable {
		if hub := client.effectiveHub(); hub != nil {
			hub.notifyAgentReady(client.Id)
		}
	}
}

func sanitizeReportedVersion(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > maxReportedVersionLength {
		v = v[:maxReportedVersionLength]
	}
	return strings.ToValidUTF8(v, "")
}

// applyReportedHealth stores the reported health and returns the health event
// the change triggers, if any, and whether the health of one of the agent's
// applications changed. Transitions are detected with conditional updates so
// concurrent reports cannot notify twice.
//
// Only Healthy→Unhealthy/Stopped/Degraded and back to Healthy notify; stopped
// and degraded applications count as unhealthy for notifications. Unknown→Unhealthy
// is deliberately silent: health is reset to Unknown on every disconnect, so it
// would re-announce unhealthy apps after each agent reconnect. Apps that are
// currently deploying are skipped, as the deployment reports its own outcome.
func applyReportedHealth(ctx context.Context, agentId, applicationId string, health models.HealthStatus) (models.NotificationEvent, bool, error) {
	var event models.NotificationEvent
	transition := gorm.G[models.Application](db.DB).Where("id = ? AND agent_id = ?", applicationId, agentId)
	switch health {
	case models.Unhealthy, models.Stopped, models.Degraded:
		event = models.NotificationEventHealthUnhealthy
		transition = transition.Where("health_status = ? AND sync_status <> ?", models.Healthy, models.Syncing)
	case models.Healthy:
		event = models.NotificationEventHealthRecovered
		transition = transition.Where("health_status IN ?", []models.HealthStatus{models.Unhealthy, models.Stopped, models.Degraded})
	}

	if event != "" {
		rowsAffected, err := transition.Update(ctx, "health_status", health)
		if err != nil {
			return "", false, err
		}
		if rowsAffected > 0 {
			return event, true, nil
		}
	}

	rowsAffected, err := gorm.G[models.Application](db.DB).
		Where("id = ? AND agent_id = ? AND health_status <> ?", applicationId, agentId, health).
		Update(ctx, "health_status", health)
	return "", rowsAffected > 0, err
}

// recordHealthHistory adds a reported health to the application's health
// history. Reports that do not change the application's health are only
// recorded once per connection: the history can lag behind the stored health
// after a hub restart, which records the agent as offline but keeps the health.
func recordHealthHistory(ctx context.Context, client *Client, status *messages.ApplicationStatus, health models.HealthStatus, changed bool) error {
	if !changed {
		if client.healthHistorySynced(status.ApplicationId) {
			return nil
		}
		// Unchanged reports update no row, so ownership is checked separately.
		owned, err := gorm.G[models.Application](db.DB).
			Where("id = ? AND agent_id = ?", status.ApplicationId, client.Id).
			Count(ctx, "*")
		if err != nil || owned == 0 {
			return err
		}
	}
	if _, err := healthhistory.Record(ctx, models.ApplicationHealthChange{
		ApplicationId: status.ApplicationId,
		Status:        health,
		Services:      failingServices(status.Services),
	}); err != nil {
		return err
	}
	client.markHealthHistorySynced(status.ApplicationId)
	return nil
}

func notifyHealthChange(ctx context.Context, applicationId string, event models.NotificationEvent, health models.HealthStatus, log *zerolog.Logger) {
	app, err := gorm.G[models.Application](db.DB).Select("id", "name").Where("id = ?", applicationId).First(ctx)
	if err != nil {
		log.Error().Err(err).Str("applicationId", applicationId).Msg("failed to load application for health notification")
		return
	}

	message := "Application " + app.Name.String() + " is healthy again"
	errMsg := ""
	switch health {
	case models.Unhealthy:
		message, errMsg = "Application "+app.Name.String()+" is unhealthy", "unhealthy"
	case models.Stopped:
		message, errMsg = "Application "+app.Name.String()+" is stopped", "stopped"
	case models.Degraded:
		message, errMsg = "Application "+app.Name.String()+" is degraded", "degraded"
	}
	sendApplicationNotification(applicationId, event, applicationMessage(&app, message, errMsg), log)
}

// reportedApplicationHealth derives the application health from a status
// report. Agents report a partially failing application as unhealthy; when at
// least one of its services is still healthy, the hub records it as degraded.
func reportedApplicationHealth(status *messages.ApplicationStatus) models.HealthStatus {
	health := protoHealthToModel(status.GetHealth())
	if health != models.Unhealthy {
		return health
	}
	for _, service := range status.Services {
		if service.GetHealth() == messages.HealthStatus_HEALTH_STATUS_HEALTHY {
			return models.Degraded
		}
	}
	return health
}

// failingServices returns the services of a status report that are not
// healthy, which give context to incidents in the health history.
func failingServices(services []*messages.ServiceStatus) []models.ServiceHealth {
	var failing []models.ServiceHealth
	for _, service := range services {
		if service == nil || service.GetHealth() == messages.HealthStatus_HEALTH_STATUS_HEALTHY {
			continue
		}
		failing = append(failing, models.ServiceHealth{Name: service.GetName(), Status: protoHealthToModel(service.GetHealth())})
	}
	return failing
}

func protoHealthToModel(h messages.HealthStatus) models.HealthStatus {
	switch h {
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

func failRunningDeploymentEventsForAgent(ctx context.Context, agentID string, log *zerolog.Logger) {
	// A rollback is not retried, so its failure is announced like any other.
	rollbacks, err := gorm.G[models.ApplicationEvent](db.DB).
		Select("id", "application_id").
		Where(
			"status = ? AND type = ? AND application_id IN (SELECT id FROM applications WHERE agent_id = ?)",
			models.ApplicationEventRunning,
			models.ApplicationEventRollback,
			agentID,
		).
		Find(ctx)
	if err != nil {
		log.Error().Err(err).Str("agent_id", agentID).Msg("Failed to load running rollbacks after disconnect")
	}

	now := time.Now()
	errorMessage := "agent disconnected before the deployment result was received"
	_, err = gorm.G[models.ApplicationEvent](db.DB).
		Where(
			"status = ? AND type IN ? AND application_id IN (SELECT id FROM applications WHERE agent_id = ?)",
			models.ApplicationEventRunning,
			[]models.ApplicationEventType{models.ApplicationEventDeployment, models.ApplicationEventRollback},
			agentID,
		).
		// Deployments under a health gate already reported their result.
		Where(applicationevents.NotVerifyingCondition, models.DeploymentVerifying).
		Select("Status", "ErrorMessage", "CompletedAt").
		Updates(ctx, models.ApplicationEvent{
			Status:       models.ApplicationEventFailed,
			ErrorMessage: &errorMessage,
			CompletedAt:  &now,
		})
	if err != nil {
		log.Error().Err(err).Str("agent_id", agentID).Msg("Failed to complete running deployment events after disconnect")
		return
	}

	for i := range rollbacks {
		app, err := gorm.G[models.Application](db.DB).Select("id", "name").Where("id = ?", rollbacks[i].ApplicationId).First(ctx)
		if err != nil {
			log.Error().Err(err).Str("applicationId", rollbacks[i].ApplicationId).Msg("Failed to load application for rollback notification")
			continue
		}
		sendApplicationNotification(app.Id, models.NotificationEventRollbackFailed, applicationMessage(&app, "Error: rollback failed for "+app.Name.String()+": "+errorMessage, errorMessage), log)
	}
}

func decodeAgentSigningPublicKey(encoded string) (ed25519.PublicKey, error) {
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode agent signing public key: %w", err)
	}
	if len(decoded) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("agent signing public key has invalid length %d, want %d", len(decoded), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(decoded), nil
}

func decodeAgentMLDSAPublicKey(encoded string) (*mldsa.PublicKey, error) {
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode agent ML-DSA public key: %w", err)
	}
	publicKey, err := mldsa.NewPublicKey(mldsa.MLDSA65(), decoded)
	if err != nil {
		return nil, fmt.Errorf("parse agent ML-DSA public key: %w", err)
	}
	return publicKey, nil
}

func performHandshake(conn WSConn, agentID string, agentSigningPubKey ed25519.PublicKey, agentMLDSAPubKey *mldsa.PublicKey, log *zerolog.Logger) (*wscrypto.Session, error) {
	hubKeys, err := wscrypto.GenerateHubKeys()
	if err != nil {
		return nil, err
	}

	sig, mldsaSig, err := auth.SignHandshake(wscrypto.HandshakeSignaturePayload(hubKeys.MLKEMEncapKey, hubKeys.X25519PublicKey, agentID))
	if err != nil {
		return nil, err
	}

	init := &messages.ServerMessage{
		Payload: &messages.ServerMessage_KeyExchangeInit{
			KeyExchangeInit: &messages.KeyExchangeInit{
				MlkemEncapsulationKey: hubKeys.MLKEMEncapKey,
				X25519PublicKey:       hubKeys.X25519PublicKey,
				HubSignature:          sig,
				HubMldsaSignature:     mldsaSig,
				HubMldsaPublicKey:     auth.HandshakeMLDSAPublicKey(),
			},
		},
	}
	initData, err := proto.Marshal(init)
	if err != nil {
		return nil, err
	}
	if err := conn.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
		return nil, err
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, initData); err != nil {
		return nil, err
	}

	if err := conn.SetReadDeadline(time.Now().Add(handshakeTimeout)); err != nil {
		return nil, err
	}
	_, data, err := conn.ReadMessage()
	if err != nil {
		return nil, err
	}

	clientMsg := &messages.ClientMessage{}
	if err := proto.Unmarshal(data, clientMsg); err != nil {
		return nil, err
	}
	resp, ok := clientMsg.Payload.(*messages.ClientMessage_KeyExchangeResponse)
	if !ok {
		return nil, fmt.Errorf("expected KeyExchangeResponse, got %T", clientMsg.Payload)
	}

	responsePayload := wscrypto.AgentResponseSignaturePayload(hubKeys.MLKEMEncapKey, hubKeys.X25519PublicKey, resp.KeyExchangeResponse.MlkemCiphertext, resp.KeyExchangeResponse.AgentX25519PublicKey, agentID)
	if !ed25519.Verify(agentSigningPubKey, responsePayload, resp.KeyExchangeResponse.AgentSignature) {
		return nil, errors.New("agent signature verification failed: agent identity not confirmed")
	}
	if err := mldsa.Verify(agentMLDSAPubKey, responsePayload, resp.KeyExchangeResponse.AgentMldsaSignature, nil); err != nil {
		return nil, fmt.Errorf("agent ML-DSA signature verification failed: agent identity not confirmed: %w", err)
	}

	sessionKey, err := wscrypto.HubDeriveSessionKey(hubKeys, resp.KeyExchangeResponse.MlkemCiphertext, resp.KeyExchangeResponse.AgentX25519PublicKey, agentID)
	if err != nil {
		return nil, err
	}

	log.Debug().Str("agent_id", agentID).Msg("WS handshake complete")
	return wscrypto.NewSession(sessionKey, wscrypto.RoleHub)
}

func resendSettingsForDisabledAutoUpdates(ctx context.Context, agentID string, log *zerolog.Logger) {
	count, err := gorm.G[models.Application](db.DB).
		Where("agent_id = ? AND auto_update_disabled_services NOT IN ('[]', 'null')", agentID).
		Count(ctx, "id")
	if err != nil {
		log.Error().Err(err).Str("agent_id", agentID).Msg("failed to look up applications with services without automatic image updates")
		return
	}
	if count > 0 {
		SendAgentSettings(ctx, agentID, log)
	}
}
