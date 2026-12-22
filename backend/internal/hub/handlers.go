package hub

import (
	"fmt"
	"net/http"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applications"
	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/mcpserver"
	"github.com/OrcaCD/orca-cd/internal/hub/middleware"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications"
	"github.com/OrcaCD/orca-cd/internal/hub/routes"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/OrcaCD/orca-cd/internal/version"
	"github.com/gin-gonic/gin"
)

func newContainerRateLimit(demo bool) gin.HandlerFunc {
	// Everyone shares the demo user
	if demo {
		return middleware.RateLimit(time.Second, 20)
	}
	return middleware.RateLimitPerUser(time.Second, 20)
}

func RegisterRoutes(router *gin.Engine, cfg Config) error {
	if !cfg.Demo {
		if err := routes.InitPasskeys(cfg.AppURL); err != nil && !cfg.DisableLocalAuth {
			return fmt.Errorf("configure passkeys: %w", err)
		}
	}
	routes.LocalAuthDisabled = cfg.DisableLocalAuth
	routes.OIDCAppURL = cfg.AppURL
	routes.DemoMode = cfg.Demo
	routes.SetAdminSystemInfoConfig(routes.AdminSystemInfoConfig{
		Host:                   cfg.Host,
		Port:                   cfg.Port,
		LogLevel:               cfg.LogLevel.String(),
		TrustedProxies:         cfg.TrustedProxies,
		AllowedIPs:             cfg.AllowedIPs,
		AppURL:                 cfg.AppURL,
		DisableLocalAuth:       cfg.DisableLocalAuth,
		DisableComposeSettings: cfg.DisableComposeSettings,
		Version:                version.Version,
		Commit:                 version.Commit,
		BuildDate:              version.BuildDate,
	})
	routes.SetAdminDiagnosticsConfig(routes.AdminDiagnosticsConfig{
		TrustedProxiesCount:   len(cfg.TrustedProxies),
		AllowedIPsCount:       len(cfg.AllowedIPs),
		SkipAgentVersionCheck: cfg.SkipAgentVersionCheck,
		AllowDowngrade:        cfg.AllowDowngrade,
		Version:               version.Version,
		Commit:                version.Commit,
	})
	routes.SetRepositoriesConfig(cfg.AppURL)
	routes.SetGitHubActionsConfig(cfg.AppURL)
	notifications.SetAppURL(cfg.AppURL)

	mcpEnabled := !cfg.DisableMCP && !cfg.Demo
	// The consent page is part of the web UI at the app URL, which is served by
	// Vite in development, when the hub runs with DisableUI.
	if mcpEnabled {
		if err := routes.InitOAuth(cfg.AppSecret, cfg.AppURL); err != nil {
			return err
		}
		// MCP clients find the authorization server through the metadata of the
		// endpoint (RFC 9728).
		metadataMethods := []string{http.MethodGet, http.MethodOptions}
		router.Match(metadataMethods, "/.well-known/oauth-protected-resource/api/v1/mcp", routes.OAuthProtectedResourceMetadataHandler())
		router.Match(metadataMethods, "/.well-known/oauth-authorization-server", routes.OAuthCORS, routes.OAuthAuthorizationServerMetadataHandler)
	}

	api := router.Group("/api/v1")
	{
		api.GET("/health", routes.HealthHandler)
		api.GET("/orca", routes.OrcaHandler)
		api.GET("/auth/setup", routes.SetupHandler)

		// OIDC auth flow (public): 10 req/min per IP, burst of 5
		oidcRateLimit := middleware.RateLimit(6*time.Second, 5)
		api.GET("/auth/oidc/:id/authorize", oidcRateLimit, routes.OIDCAuthorizeHandler)
		api.GET("/auth/oidc/:id/callback", oidcRateLimit, routes.OIDCCallbackHandler)

		// Webhook endpoints: 1 req/s per IP, burst of 10
		webhookRateLimit := middleware.RateLimit(time.Second, 10)
		api.POST("/webhooks/repositories/:id", webhookRateLimit, routes.WebhookHandler)
		api.POST("/webhooks/images/:id", webhookRateLimit, routes.ImagePullWebhookHandler)
		api.POST("/github-actions", webhookRateLimit, routes.GitHubActionsDeployHandler)
		pollRateLimit := middleware.RateLimit(time.Second, 10)
		api.GET("/github-actions/triggers/:id", pollRateLimit, routes.GitHubActionsTriggerStatusHandler)

		// Rate-limited auth endpoints: 10 req/min per IP, burst of 10
		authRateLimit := middleware.RateLimit(6*time.Second, 10)
		api.POST("/auth/setup/verify", authRateLimit, routes.VerifySetupCodeHandler)
		api.POST("/auth/passkeys/register/begin", authRateLimit, routes.BeginPasskeyRegistrationHandler)
		api.POST("/auth/passkeys/register/finish", authRateLimit, routes.FinishPasskeyRegistrationHandler)
		api.POST("/auth/passkeys/login/begin", authRateLimit, routes.BeginPasskeyLoginHandler)
		api.POST("/auth/passkeys/login/finish", authRateLimit, routes.FinishPasskeyLoginHandler)
		api.POST("/auth/demo", authRateLimit, routes.DemoLoginHandler)

		// OAuth for MCP clients, called by the clients themselves. Registering
		// stores nothing, but each registration is a new client.
		if mcpEnabled {
			clientMethods := []string{http.MethodPost, http.MethodOptions}
			api.Match(clientMethods, "/oauth/register", routes.OAuthCORS, middleware.RateLimit(6*time.Second, 10), routes.OAuthRegisterHandler)
			// 1 req/s per IP, burst of 10: clients refresh their tokens hourly
			api.Match(clientMethods, "/oauth/token", routes.OAuthCORS, middleware.RateLimit(time.Second, 10), routes.OAuthTokenHandler)
		}

		protected := api.Group("", middleware.RequireAuth())
		{
			// The account, the event stream and API tokens are only for the web UI,
			// API tokens can't use them.
			session := protected.Group("", middleware.RequireSession())
			session.GET("/auth/profile", routes.ProfileHandler)
			session.GET("/auth/profile-picture", routes.ProfilePictureHandler)
			session.PUT("/auth/profile", routes.UpdateOwnProfileHandler)
			session.GET("/auth/passkeys", routes.ListPasskeysHandler)
			session.POST("/auth/passkeys/verify/begin", authRateLimit, routes.BeginPasskeyVerificationHandler)
			session.POST("/auth/passkeys/verify/finish", authRateLimit, routes.FinishPasskeyVerificationHandler)
			session.POST("/auth/passkeys/begin", authRateLimit, routes.BeginOwnPasskeyHandler)
			session.POST("/auth/passkeys/finish", authRateLimit, routes.FinishOwnPasskeyHandler)
			session.DELETE("/auth/passkeys/:id", routes.DeletePasskeyHandler)
			session.POST("/auth/logout", routes.LogoutHandler)
			session.POST("/auth/logout-all", routes.LogoutAllHandler)

			// Creating API tokens needs a permission, but everyone can see and revoke
			// their own, for example after losing it.
			session.GET("/api-tokens", routes.ListAPITokensHandler)
			session.POST("/api-tokens", middleware.RequirePermission(models.ResourceAPIToken, models.ActionCreate), routes.CreateAPITokenHandler)
			session.DELETE("/api-tokens/:id", routes.RevokeAPITokenHandler)

			// List endpoints filter by what the user can read, the others check the
			// permission on the resource of the :id parameter.
			app := func(action models.PermissionAction) gin.HandlerFunc {
				return middleware.RequirePermission(models.ResourceApplication, action)
			}
			protected.GET("/applications", routes.ListApplicationsHandler)
			// Outside /applications, so application updates don't refetch it, see sse.TopicApplicationActivity
			protected.GET("/activity", routes.ApplicationActivityHandler)
			protected.GET("/applications/:id", app(models.ActionRead), routes.GetApplicationHandler)
			protected.GET("/applications/:id/events", app(models.ActionRead), routes.ListApplicationEventsHandler)
			protected.GET("/applications/:id/health", app(models.ActionRead), routes.GetApplicationHealthHandler)
			protected.GET("/applications/:id/env", app(models.ActionRead), routes.ListApplicationEnvHandler)
			// Saving the env redeploys the application
			protected.PUT("/applications/:id/env", app(models.ActionUpdate), app(models.ActionDeploy), routes.UpdateApplicationEnvHandler)
			protected.POST("/env/parse", routes.ParseEnvHandler)
			containerRateLimit := newContainerRateLimit(cfg.Demo)
			protected.GET("/applications/:id/containers", app(models.ActionRead), containerRateLimit, routes.ListApplicationContainersHandler)
			protected.GET("/applications/:id/containers/:containerId/inspect", app(models.ActionInspect), containerRateLimit, routes.InspectApplicationContainerHandler)
			session.GET("/applications/:id/containers/:containerId/logs/stream", app(models.ActionInspect), containerRateLimit, routes.ContainerLogsStreamHandler)
			session.GET("/applications/:id/containers/:containerId/stats/stream", app(models.ActionRead), containerRateLimit, routes.ContainerStatsStreamHandler)
			protected.GET("/applications/:id/containers/:containerId/logs/download", app(models.ActionInspect), containerRateLimit, routes.ContainerLogsDownloadHandler)

			protected.POST("/applications", app(models.ActionCreate), routes.CreateApplicationHandler)
			protected.POST("/applications/:id/deploy", app(models.ActionDeploy), routes.DeployApplicationHandler)
			protected.POST("/applications/:id/pull-images", app(models.ActionPullImages), routes.PullApplicationImagesHandler)
			protected.POST("/applications/:id/services/:action", app(models.ActionDeploy), routes.RunApplicationServiceActionHandler)
			protected.POST("/applications/:id/deployments/:deploymentId/rollback", app(models.ActionRollback), routes.RollbackApplicationHandler)
			protected.POST("/applications/:id/resume-auto-sync", app(models.ActionRollback), routes.ResumeApplicationAutoSyncHandler)
			protected.PUT("/applications/:id/rollback/settings", app(models.ActionUpdate), routes.UpdateRollbackSettingsHandler)
			protected.PUT("/applications/:id/release-age/settings", app(models.ActionUpdate), routes.UpdateReleaseAgeSettingsHandler)
			protected.PUT("/applications/:id/release-age/services/:service", app(models.ActionPullImages), routes.UpdateServiceReleaseAgeHandler)
			protected.PUT("/applications/:id/auto-update/services/:service", app(models.ActionPullImages), routes.UpdateServiceAutoUpdateHandler)
			protected.GET("/applications/:id/image-updates", app(models.ActionRead), routes.ListApplicationImageUpdatesHandler)
			protected.GET("/settings/release-age", routes.GetReleaseAgeSettingsHandler)
			protected.PUT("/applications/:id", app(models.ActionUpdate), routes.UpdateApplicationHandler)
			protected.DELETE("/applications/:id", app(models.ActionDelete), routes.DeleteApplicationHandler)
			// Anyone with the webhook URL can pull the images of the application
			protected.POST("/applications/:id/image-webhook", app(models.ActionUpdate), app(models.ActionPullImages), routes.GenerateImagePullWebhookHandler)
			protected.DELETE("/applications/:id/image-webhook", app(models.ActionUpdate), routes.RevokeImagePullWebhookHandler)

			repo := func(action models.PermissionAction) gin.HandlerFunc {
				return middleware.RequirePermission(models.ResourceRepository, action)
			}
			protected.GET("/repositories", routes.ListRepositoriesHandler)
			protected.GET("/repositories/:id", repo(models.ActionRead), routes.GetRepositoryHandler)
			protected.POST("/repositories", repo(models.ActionCreate), routes.CreateRepositoryHandler)
			protected.DELETE("/repositories/:id", repo(models.ActionDelete), routes.DeleteRepositoryHandler)
			protected.POST("/repositories/test-connection", routes.TestConnectionHandler)
			protected.PUT("/repositories/:id", repo(models.ActionUpdate), routes.UpdateRepositoryHandler)
			protected.GET("/repositories/:id/branches", repo(models.ActionRead), routes.ListRepositoryBranchesHandler)
			protected.GET("/repositories/:id/tree", repo(models.ActionRead), routes.ListRepositoryTreeHandler)
			protected.GET("/repositories/:id/workflows", repo(models.ActionRead), routes.ListRepositoryWorkflowsHandler)
			protected.POST("/repositories/:id/sync", repo(models.ActionSync), routes.SyncRepositoryHandler)

			agent := func(action models.PermissionAction) gin.HandlerFunc {
				return middleware.RequirePermission(models.ResourceAgent, action)
			}
			protected.GET("/agents", routes.ListAgentsHandler)
			protected.POST("/agents", agent(models.ActionCreate), routes.CreateAgentHandler)
			protected.GET("/agents/:id", agent(models.ActionRead), routes.GetAgentHandler)
			session.GET("/agents/:id/logs/stream", agent(models.ActionInspect), containerRateLimit, routes.AgentLogsStreamHandler)
			protected.PUT("/agents/:id", agent(models.ActionUpdate), routes.UpdateAgentHandler)
			protected.POST("/agents/:id/rotate-token", agent(models.ActionUpdate), routes.RotateAgentTokenHandler)
			protected.POST("/agents/:id/upgrade", agent(models.ActionUpgrade), routes.UpgradeAgentHandler)
			protected.DELETE("/agents/:id", agent(models.ActionDelete), routes.DeleteAgentHandler)

			notification := func(action models.PermissionAction) gin.HandlerFunc {
				return middleware.RequirePermission(models.ResourceNotification, action)
			}
			protected.POST("/notifications", notification(models.ActionCreate), routes.CreateNotificationHandler)
			protected.POST("/notifications/validate-template", notification(models.ActionCreate), routes.ValidateMessageTemplateHandler)
			protected.GET("/notifications", routes.ListNotificationsHandler)
			protected.PUT("/notifications/:id", notification(models.ActionUpdate), routes.UpdateNotificationHandler)
			protected.PUT("/notifications/:id/enabled", notification(models.ActionUpdate), routes.SetNotificationEnabledHandler)
			protected.DELETE("/notifications/:id", notification(models.ActionDelete), routes.DeleteNotificationHandler)
			protected.POST("/notifications/:id/test", notification(models.ActionUpdate), routes.TestNotificationHandler)

			// Without the routes, the endpoints are a plain 404 instead of an auth error.
			// Demo mode blocks the POST requests MCP is made of.
			if mcpEnabled {
				// MCP clients open a GET stream and end sessions with DELETE, which the
				// stateless server answers with 405 instead of a 404. A 401 tells
				// clients where to authorize, so it is checked before RequireAuth.
				// Clients in a browser send a preflight first.
				api.Match([]string{http.MethodGet, http.MethodPost, http.MethodDelete, http.MethodOptions}, "/mcp", routes.MCPCORS,
					middleware.BearerChallenge(routes.MCPAuthChallenge()), middleware.RequireAuth(), mcpserver.Handler())

				// The consent page of the web UI. A client can't approve itself with
				// an API token.
				// Both can make the hub fetch the metadata document of a client.
				consentRateLimit := middleware.RateLimitPerUser(6*time.Second, 10)
				session.GET("/oauth/authorize", consentRateLimit, routes.OAuthAuthorizationRequestHandler)
				session.POST("/oauth/authorize", consentRateLimit, routes.OAuthAuthorizeHandler)
			}

			// The demo data never changes, so there is nothing to stream, and the
			// per-user connection cap would let one visitor block the others
			if !cfg.Demo {
				session.GET("/events", routes.SSEHandler)
			}
		}

		admin := api.Group("/admin", middleware.RequireAuth(), middleware.RequireAdmin())
		{
			admin.GET("/system-info", routes.AdminSystemInfoHandler)
			admin.GET("/diagnostics", routes.AdminDiagnosticsHandler)
			admin.PUT("/settings/release-age", routes.AdminUpdateReleaseAgeSettingsHandler)

			admin.GET("/audit-logs", routes.AdminListAuditLogsHandler)

			admin.GET("/users", routes.AdminListUsersHandler)
			admin.POST("/users", routes.AdminCreateUserHandler)
			admin.GET("/users/:id", routes.AdminGetUserHandler)
			admin.PUT("/users/:id", routes.AdminUpdateUserHandler)
			admin.DELETE("/users/:id", routes.AdminDeleteUserHandler)

			admin.GET("/roles", routes.AdminListRolesHandler)
			admin.POST("/roles", routes.AdminCreateRoleHandler)
			admin.GET("/roles/:id", routes.AdminGetRoleHandler)
			admin.PUT("/roles/:id", routes.AdminUpdateRoleHandler)
			admin.DELETE("/roles/:id", routes.AdminDeleteRoleHandler)

			admin.GET("/api-tokens", middleware.RequireSession(), routes.AdminListAPITokensHandler)
			admin.DELETE("/api-tokens/:id", middleware.RequireSession(), routes.AdminRevokeAPITokenHandler)

			admin.GET("/oidc-providers", routes.AdminListOIDCProvidersHandler)
			admin.POST("/oidc-providers", routes.AdminCreateOIDCProviderHandler)
			admin.GET("/oidc-providers/:id", routes.AdminGetOIDCProviderHandler)
			admin.PUT("/oidc-providers/:id", routes.AdminUpdateOIDCProviderHandler)
			admin.DELETE("/oidc-providers/:id", routes.AdminDeleteOIDCProviderHandler)
		}

		sse.DefaultBroker = sse.NewBroker(&Log)

		h := websocket.NewHub(&Log)
		websocket.DefaultHub = h
		d := application_deployer.NewApplicationDeployer(h, &Log)
		application_deployer.DefaultApplicationDeployer = d

		// Agents cannot connect in demo mode, as the seeded data is read-only
		if !cfg.Demo {
			h.SetOnAgentReady(func(agentID string) {
				applications.DefaultCatchUp.Schedule(agentID)
			})
			h.SetOnAgentDisconnected(func(agentID string) {
				applications.DefaultCatchUp.CancelAgent(agentID)
			})
			h.SetOnDeployComplete(func(agentID, applicationID string) {
				applications.DefaultCatchUp.NotifyDeployComplete(agentID, applicationID)
			})

			w := websocket.NewWorker(h, &Log)
			w.Start()
			h.SetWorker(w)

			// Rate-limit reconnects: 20 req/min per IP, burst of 5
			wsRateLimit := middleware.RateLimit(3*time.Second, 5)
			api.GET("/ws", wsRateLimit, websocket.WsHandler(h, &Log))
		}
	}

	if !cfg.DisableUI {
		err := middleware.RegisterStatic(router)
		if err != nil {
			return err
		}
	}

	return nil
}
