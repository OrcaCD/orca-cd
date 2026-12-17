package hub

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/applications"
	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/composeconfig"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/githubactions"
	"github.com/OrcaCD/orca-cd/internal/hub/healthhistory"
	"github.com/OrcaCD/orca-cd/internal/hub/middleware"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/setupcode"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/OrcaCD/orca-cd/internal/shared/httpclient"
	"github.com/OrcaCD/orca-cd/internal/shared/logger"
	"github.com/OrcaCD/orca-cd/internal/shared/utils"
	"github.com/OrcaCD/orca-cd/internal/version"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type Config struct {
	Host             string
	Port             string
	LogLevel         zerolog.Level
	LogJSON          bool
	TrustedProxies   []string
	AllowedIPs       []string
	AppURL           string
	AppSecret        string
	DisableLocalAuth bool
	Demo             bool
	DisableUI        bool
	DisableMCP       bool
	// DisableComposeSettings turns x-orcacd in compose files off for every
	// application.
	DisableComposeSettings bool
	SkipAgentVersionCheck  bool
	AllowDowngrade         bool
	CACertFile             string
}

func DefaultConfig() (Config, error) {
	host := os.Getenv("HOST")
	port := os.Getenv("PORT")
	logLevelStr := os.Getenv("LOG_LEVEL")
	appSecret := os.Getenv("APP_SECRET")

	disableLocalAuth := utils.EnvBool("DISABLE_LOCAL_AUTH")
	demo := utils.EnvBool("DEMO")
	disableUI := utils.EnvBool("DISABLE_UI")
	disableMCP := utils.EnvBool("DISABLE_MCP")
	disableComposeSettings := utils.EnvBool("DISABLE_COMPOSE_SETTINGS")
	skipAgentVersionCheck := utils.EnvBool("SKIP_AGENT_VERSION_CHECK")
	allowDowngrade := utils.EnvBool("ALLOW_DOWNGRADE")
	if port == "" {
		port = "8080"
	}

	logLevel, err := zerolog.ParseLevel(logLevelStr)
	if err != nil || logLevelStr == "" {
		logLevel = zerolog.InfoLevel
	}

	logJSON := utils.EnvBool("LOG_JSON")

	var trustedProxies []string
	for entry := range strings.SplitSeq(os.Getenv("TRUSTED_PROXIES"), ",") {
		if s := strings.TrimSpace(entry); s != "" {
			trustedProxies = append(trustedProxies, s)
		}
	}

	var allowedIPs []string
	for entry := range strings.SplitSeq(os.Getenv("ALLOWED_IPS"), ",") {
		if s := strings.TrimSpace(entry); s != "" {
			allowedIPs = append(allowedIPs, s)
		}
	}

	appURL, err := parseAppURL(os.Getenv("APP_URL"))
	if err != nil {
		return Config{}, err
	}

	if appSecret == "" || len(appSecret) < 32 {
		return Config{}, errors.New("invalid app secret: must be minimum 32 characters")
	}

	return Config{
		Host:                   host,
		Port:                   port,
		LogLevel:               logLevel,
		LogJSON:                logJSON,
		TrustedProxies:         trustedProxies,
		AllowedIPs:             allowedIPs,
		AppURL:                 appURL,
		AppSecret:              appSecret,
		DisableLocalAuth:       disableLocalAuth,
		Demo:                   demo,
		DisableUI:              disableUI,
		DisableMCP:             disableMCP,
		DisableComposeSettings: disableComposeSettings,
		SkipAgentVersionCheck:  skipAgentVersionCheck,
		AllowDowngrade:         allowDowngrade,
		CACertFile:             os.Getenv("CA_CERT_FILE"),
	}, nil
}

// Must not be lower than the webhook body limit in routes.
const maxRequestBodyBytes = 10 << 20 // 10 MiB

var Log = logger.New("hub")

func Run(cfg Config) error {
	gin.SetMode(gin.ReleaseMode)
	logger.Configure(cfg.LogJSON, cfg.LogLevel)

	if cfg.Demo {
		httpclient.Disable()
	}

	if cfg.CACertFile != "" {
		if err := httpclient.TrustExtraCACerts(cfg.CACertFile); err != nil {
			Log.Error().Err(err).Msg("failed to load extra CA certificates")
			return err
		}
	}

	version.SkipMinAgentVersion = cfg.SkipAgentVersionCheck
	if cfg.SkipAgentVersionCheck {
		Log.Warn().Msg("SKIP_AGENT_VERSION_CHECK is set, the minimum agent version is not enforced, do not use in production")
	}

	if err := crypto.Init(cfg.AppSecret); err != nil {
		Log.Error().Err(err).Msg("failed to init crypto")
		return err
	}

	if err := auth.Init(cfg.AppSecret, cfg.AppURL); err != nil {
		Log.Error().Err(err).Msg("failed to init auth")
		return err
	}

	if err := initDataDir(); err != nil {
		Log.Error().Err(err).Msg("failed to initialize data directory")
		return err
	}

	db.AllowDowngrade = cfg.AllowDowngrade
	dbLogger := Log.With().Str("component", "gorm").Logger()
	err := db.Connect(dbLogger, cfg.LogLevel, cfg.Demo)
	if err != nil {
		Log.Error().Err(err).Msg("failed to connect to database")
		return err
	}
	defer func() {
		_ = db.Close()
	}()

	if err := initSetupCode(context.Background(), cfg.AppURL); err != nil {
		Log.Error().Err(err).Msg("failed to init setup code")
		return err
	}

	// The demo database is read-only and no agents or git providers are reachable,
	// so none of the background workers can do anything useful.
	composeconfig.Disabled = cfg.DisableComposeSettings
	if !cfg.Demo {
		recoverInterruptedState(context.Background(), &Log)
		if cfg.DisableComposeSettings {
			releaseManagedSettings(context.Background(), &Log)
		}

		applications.DefaultQueue = applications.NewQueue(&Log)
		applications.DefaultQueue.Start()

		applications.DefaultPoller = applications.NewPoller(&Log)
		applications.DefaultPoller.Start()
		defer applications.DefaultPoller.Stop()

		applications.DefaultImagePullDebouncer = applications.NewImagePullDebouncer(&Log)
		defer applications.DefaultImagePullDebouncer.Stop()

		applications.DefaultCatchUp = applications.NewCatchUpCoordinator(&Log)
		defer applications.DefaultCatchUp.Stop()

		defer db.StartVacuumScheduler()()
		defer healthhistory.StartPruner(&Log)()
		defer githubactions.StartPruner(&Log)()
		defer websocket.StartHealthGate(&Log)()
	}

	router := gin.New()

	router.Use(middleware.RequestLogger(Log))

	router.Use(middleware.Recovery(Log))
	if err := router.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return err
	}
	if len(cfg.TrustedProxies) == 0 {
		Log.Warn().Msg("no trusted proxies configured; in production the server should always run behind a reverse proxy")
	}
	router.Use(middleware.SecurityHeaders())
	router.Use(middleware.IPLock(cfg.AllowedIPs))
	if cfg.Demo {
		router.Use(middleware.DemoBlocking())
	}
	router.Use(middleware.ValidateOrigin(cfg.AppURL))
	router.Use(middleware.MaxBodySize(maxRequestBodyBytes))
	router.Use(middleware.TimeoutMiddleware(30 * time.Second))

	err = RegisterRoutes(router, cfg)
	if err != nil {
		Log.Error().Err(err).Msg("failed to register routes")
		return err
	}

	addr := cfg.Host + ":" + cfg.Port

	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      35 * time.Second, // above the 30s request timeout, so timeout errors can still be written
		MaxHeaderBytes:    22 << 10,         // 22 KB
		IdleTimeout:       120 * time.Second,
	}

	Log.Info().Str("addr", addr).Str("version", version.Version).Msg("hub started")

	serverErr := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)

	select {
	case err := <-serverErr:
		Log.Error().Err(err).Msg("server error")
		return err
	case sig := <-quit:
		Log.Info().Str("signal", sig.String()).Msg("shutting down hub")
	}

	if websocket.DefaultHub != nil {
		websocket.DefaultHub.Shutdown()
	}
	sse.DefaultBroker.Shutdown()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		Log.Error().Err(err).Msg("forced shutdown")
		return err
	}

	Log.Info().Msg("hub stopped")
	return nil
}

// initSetupCode arms the first-run registration guard and logs the code, but
// only on an instance without users.
func initSetupCode(ctx context.Context, appURL string) error {
	count, err := gorm.G[models.User](db.DB).Count(ctx, "*")
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	if err := setupcode.Generate(); err != nil {
		return err
	}

	code := setupcode.Code()
	Log.Warn().
		Str("code", code).
		Str("url", appURL+"/register#setup-code="+code).
		Msg("first-run setup required: open the url or enter the setup code to create the admin account")
	return nil
}

// recoverInterruptedState resets agents, repositories, applications, and history events
// left mid-operation by a previous crash or restart. Failures are logged and do
// not block startup. No SSE update is published: clients are not connected yet.
func recoverInterruptedState(ctx context.Context, log *zerolog.Logger) {
	// Reset repositories stuck in syncing status from a previous crash.
	resetSyncStatus := db.DB.WithContext(ctx).
		Model(&models.Repository{}).
		Where("sync_status = ?", models.SyncStatusSyncing).
		Update("sync_status", models.SyncStatusUnknown)
	if resetSyncStatus.Error != nil {
		log.Warn().Err(resetSyncStatus.Error).Msg("failed to reset repositories stuck in syncing status")
	}

	// Reset applications stuck in syncing status from a previous crash, so a
	// deploy interrupted by a hub or agent restart does not spin forever.
	resetAppSyncStatus := db.DB.WithContext(ctx).
		Model(&models.Application{}).
		Where("sync_status = ?", models.Syncing).
		Update("sync_status", models.OutOfSync)
	if resetAppSyncStatus.Error != nil {
		log.Warn().Err(resetAppSyncStatus.Error).Msg("failed to reset applications stuck in syncing status")
	}

	recoverApplicationHealth(ctx, log)

	// No agent is connected yet, mark all agents as offline
	if _, err := gorm.G[models.Agent](db.DB).
		Where("status <> ?", models.AgentStatusOffline).
		Update(ctx, "status", models.AgentStatusOffline); err != nil {
		log.Warn().Err(err).Msg("failed to reset agent status")
	}

	if _, err := deployments.InterruptAllPending(ctx, interruptedHubRestartMessage); err != nil {
		log.Warn().Err(err).Msg("failed to preserve interrupted deployments for catch-up")
		if discardErr := deployments.DiscardAllPending(ctx); discardErr != nil {
			log.Warn().Err(discardErr).Msg("failed to discard pending deployments at startup")
		}
	}

	recovered, err := applicationevents.RecoverRunning(ctx, "hub restarted before the operation result was received")
	if err != nil {
		log.Warn().Err(err).Msg("failed to recover interrupted application events")
	} else if recovered > 0 {
		log.Info().Int64("count", recovered).Msg("marked interrupted application events as failed")
	}
}

const interruptedHubRestartMessage = "hub restarted before the deployment result was received; queued for automatic catch-up on reconnect"

// releaseManagedSettings lets the settings that came from x-orcacd be changed
// through the API, as DISABLE_COMPOSE_SETTINGS turned x-orcacd off. They keep
// their values.
func releaseManagedSettings(ctx context.Context, log *zerolog.Logger) {
	if _, err := gorm.G[models.Application](db.DB).
		Where("managed_settings <> ?", "[]").
		Update(ctx, "managed_settings", "[]"); err != nil {
		log.Warn().Err(err).Msg("failed to release the settings managed by x-orcacd")
	}
}

// recoverApplicationHealth marks each agent offline in the health history from
// when it was last seen, as no agent is connected yet. The time the hub was
// down then shows up as a gap. The applications keep their last health so a
// change while the hub was down still notifies once the agent reconnects.
func recoverApplicationHealth(ctx context.Context, log *zerolog.Logger) {
	agents, err := gorm.G[models.Agent](db.DB).Select("id", "last_seen").Find(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("failed to load agents to recover application health")
	}
	for _, agent := range agents {
		offlineSince := time.Now()
		if agent.LastSeen != nil {
			offlineSince = *agent.LastSeen
		}
		if err := healthhistory.RecordAgentOffline(ctx, agent.Id, offlineSince); err != nil {
			log.Warn().Err(err).Str("agent_id", agent.Id).Msg("failed to record application health history for offline agent")
		}
	}
}
