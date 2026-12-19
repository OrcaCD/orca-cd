package db

import (
	"context"
	"errors"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/apitoken"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/version"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const DemoUserID = "demo-user"

const (
	demoSeedUserID         = DemoUserID
	demoSeedUserEmail      = "demo@orcacd.dev"
	demoSeedUserName       = "Demo User"
	demoSeedMemberID       = "demo-member"
	demoSeedMemberEmail    = "sam@orcacd.dev"
	demoSeedMemberName     = "Sam Example"
	demoSeedAgentID        = "demo-agent"
	demoSeedAgentName      = "Prod Server"
	demoSeedAgentKeyID     = "demo-agent-key"
	demoSeedAgentTwoID     = "demo-agent-staging"
	demoSeedAgentTwoName   = "Staging Server"
	demoSeedAgentTwoKeyID  = "demo-agent-staging-key"
	demoSeedRepositoryID   = "demo-repository"
	demoSeedRepositoryName = "OrcaCD/demo-app"
	demoSeedRepositoryURL  = "https://github.com/OrcaCD/demo-app"

	demoSeedSignedRepositoryID   = "demo-repository-signed"
	demoSeedSignedRepositoryName = "OrcaCD/demo-infrastructure"
	demoSeedSignedRepositoryURL  = "https://github.com/OrcaCD/demo-infrastructure"

	demoSeedCommitSigningKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAILzLKC57O0T9rFN/f1l8+X4tAzHb1b8+LMaAJoDFAQ9/"
)

var ErrDemoOnExistingDatabase = errors.New("demo mode cannot be enabled on a database that contains non-demo users, use an empty data directory")

var ErrNonDemoOnDemoDatabase = errors.New("the database contains the public demo users, refusing to start without DEMO=true, use an empty data directory")

func refuseDemoDatabase(db *gorm.DB) error {
	count, err := gorm.G[models.User](db).
		Where("id IN ?", []string{demoSeedUserID, demoSeedMemberID}).
		Count(context.Background(), "*")
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrNonDemoOnDemoDatabase
	}
	return nil
}

// The Demo Web App sets its icon, image polling and release ages in x-orcacd, so
// they are read-only in the UI, while its rollback settings can be edited.
// demoWebManagedSettings must list the keys of that block.
const demoWebComposeFile = `x-orcacd:
  icon: globe
  image-poll:
    enabled: true
    interval: 5m
  delete-old-images: true
  release-age:
    minimum: 1d

services:
  web:
    image: ghcr.io/orcacd/demo-app:1.4.2
    ports:
      - "8080:80"
    env_file: .env
    restart: unless-stopped
    x-orcacd:
      release-age: 3d
`

const demoWebPreviousComposeFile = `x-orcacd:
  icon: globe
  image-poll:
    enabled: true
    interval: 5m
  delete-old-images: true
  release-age:
    minimum: 1d

services:
  web:
    image: ghcr.io/orcacd/demo-app:1.4.1
    ports:
      - "8080:80"
    env_file: .env
    restart: unless-stopped
    x-orcacd:
      release-age: 3d
`

var demoWebManagedSettings = []string{
	"icon", "imagePollEnabled", "imagePollIntervalSeconds", "deleteOldImages", "releaseAge.minimumSeconds",
	"releaseAge.serviceOverrides.web",
}

// The Grafana commit failed its health check, so the Monitoring Stack still runs
// the Prometheus commit, which deployed demoMonitoringPreviousComposeFile.
const demoMonitoringComposeFile = `services:
  prometheus:
    image: prom/prometheus:v3.5.0
    command:
      - --config.file=/etc/prometheus/prometheus.yml
      - --storage.tsdb.path=/prometheus
      - --storage.tsdb.retention.time=15d
      - --web.enable-lifecycle
    ports:
      - "9090:9090"
    env_file: prometheus.env
    volumes:
      - ./prometheus.yml:/etc/prometheus/prometheus.yml:ro
      - prometheus-data:/prometheus
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://localhost:9090/-/healthy"]
      interval: 30s
      timeout: 5s
      retries: 3
    restart: unless-stopped
  grafana:
    image: grafana/grafana:12.1.0
    ports:
      - "3000:3000"
    env_file: grafana.env
    volumes:
      - grafana-data:/var/lib/grafana
    depends_on:
      - prometheus
    restart: unless-stopped
  alertmanager:
    image: prom/alertmanager:v0.28.1
    command:
      - --config.file=/etc/alertmanager/alertmanager.yml
      - --storage.path=/alertmanager
    ports:
      - "9093:9093"
    volumes:
      - ./alertmanager.yml:/etc/alertmanager/alertmanager.yml:ro
      - alertmanager-data:/alertmanager
    restart: unless-stopped
  blackbox-exporter:
    image: prom/blackbox-exporter:v0.27.0
    command:
      - --config.file=/etc/blackbox/blackbox.yml
    volumes:
      - ./blackbox.yml:/etc/blackbox/blackbox.yml:ro
    restart: unless-stopped
volumes:
  prometheus-data:
  alertmanager-data:
  grafana-data:
`

const demoMonitoringPreviousComposeFile = `services:
  prometheus:
    image: prom/prometheus:v3.5.0
    command:
      - --config.file=/etc/prometheus/prometheus.yml
      - --storage.tsdb.path=/prometheus
      - --storage.tsdb.retention.time=15d
      - --web.enable-lifecycle
    ports:
      - "9090:9090"
    env_file: prometheus.env
    volumes:
      - ./prometheus.yml:/etc/prometheus/prometheus.yml:ro
      - prometheus-data:/prometheus
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://localhost:9090/-/healthy"]
      interval: 30s
      timeout: 5s
      retries: 3
    restart: unless-stopped
  alertmanager:
    image: prom/alertmanager:v0.28.1
    command:
      - --config.file=/etc/alertmanager/alertmanager.yml
      - --storage.path=/alertmanager
    ports:
      - "9093:9093"
    volumes:
      - ./alertmanager.yml:/etc/alertmanager/alertmanager.yml:ro
      - alertmanager-data:/alertmanager
    restart: unless-stopped
  blackbox-exporter:
    image: prom/blackbox-exporter:v0.27.0
    command:
      - --config.file=/etc/blackbox/blackbox.yml
    volumes:
      - ./blackbox.yml:/etc/blackbox/blackbox.yml:ro
    restart: unless-stopped
volumes:
  prometheus-data:
  alertmanager-data:
`

const demoWorkerComposeFile = `services:
  worker:
    image: ghcr.io/orcacd/demo-worker:0.9.0
    restart: unless-stopped
`

func seedDemoData(db *gorm.DB) error {
	ctx := context.Background()

	// Refuse to run on databases that hold real users. The demo users are part of
	// the seed and do not count, so older demo databases still get the newer entities.
	realUserCount, err := gorm.G[models.User](db).
		Where("id NOT IN ?", []string{demoSeedUserID, demoSeedMemberID}).
		Count(ctx, "*")
	if err != nil {
		return err
	}
	if realUserCount > 0 {
		return ErrDemoOnExistingDatabase
	}

	return db.Transaction(func(tx *gorm.DB) error {
		user, err := seedDemoUsers(ctx, tx)
		if err != nil {
			return err
		}

		if err := seedDemoAgents(ctx, tx); err != nil {
			return err
		}

		if err := seedDemoRepositories(ctx, tx, user.Id); err != nil {
			return err
		}

		if err := seedDemoApplications(ctx, tx); err != nil {
			return err
		}

		if err := seedDemoApplicationEvents(ctx, tx, user); err != nil {
			return err
		}

		if err := seedDemoImageUpdates(ctx, tx); err != nil {
			return err
		}

		if err := seedDemoNotifications(ctx, tx); err != nil {
			return err
		}

		if err := seedDemoAPITokens(ctx, tx); err != nil {
			return err
		}

		return seedDemoAuditLogs(ctx, tx, user.Id)
	})
}

func seedDemoUsers(ctx context.Context, tx *gorm.DB) (*models.User, error) {
	user := models.User{
		Id:               demoSeedUserID,
		Email:            demoSeedUserEmail,
		Name:             demoSeedUserName,
		LocalAuthEnabled: true,
	}
	if err := gorm.G[models.User](tx, clause.OnConflict{DoNothing: true}).Create(ctx, &user); err != nil {
		return nil, err
	}

	// This account cannot be used to log in
	member := models.User{
		Id:    demoSeedMemberID,
		Email: demoSeedMemberEmail,
		Name:  demoSeedMemberName,
	}
	if err := gorm.G[models.User](tx, clause.OnConflict{DoNothing: true}).Create(ctx, &member); err != nil {
		return nil, err
	}

	if err := assignDemoRole(ctx, tx, user.Id, models.RoleBuiltInAdmin); err != nil {
		return nil, err
	}
	if err := assignDemoRole(ctx, tx, member.Id, models.RoleBuiltInUser); err != nil {
		return nil, err
	}

	resolvedUser, err := gorm.G[models.User](tx).Where("email = ?", demoSeedUserEmail).First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("failed to resolve demo user after seeding")
		}
		return nil, err
	}

	return &resolvedUser, nil
}

func assignDemoRole(ctx context.Context, tx *gorm.DB, userID string, builtIn models.RoleBuiltIn) error {
	role, err := gorm.G[models.Role](tx).Where("built_in = ?", builtIn).First(ctx)
	if err != nil {
		return err
	}
	return gorm.G[models.UserRole](tx, clause.OnConflict{DoNothing: true}).Create(ctx, &models.UserRole{
		UserId: userID,
		RoleId: role.Id,
		Source: models.UserRoleSourceManual,
	})
}

func seedDemoAgents(ctx context.Context, tx *gorm.DB) error {
	now := time.Now()
	staleSeen := now.Add(-52 * time.Hour)

	agents := []models.Agent{
		{
			Id:            demoSeedAgentID,
			Name:          crypto.EncryptedString(demoSeedAgentName),
			KeyId:         crypto.EncryptedString(demoSeedAgentKeyID),
			Icon:          "server",
			Status:        models.AgentStatusOnline,
			LastSeen:      &now,
			Version:       version.Version,
			DockerVersion: "28.3.2",
		},
		{
			Id:            demoSeedAgentTwoID,
			Name:          crypto.EncryptedString(demoSeedAgentTwoName),
			KeyId:         crypto.EncryptedString(demoSeedAgentTwoKeyID),
			Icon:          "server",
			Status:        models.AgentStatusOffline,
			LastSeen:      &staleSeen,
			Version:       version.Version,
			DockerVersion: "27.5.1",
		},
	}

	for i := range agents {
		if err := gorm.G[models.Agent](tx, clause.OnConflict{DoNothing: true}).Create(ctx, &agents[i]); err != nil {
			return err
		}
	}

	if err := tx.Model(&models.Agent{}).
		Where("id IN ?", []string{demoSeedAgentID, demoSeedAgentTwoID}).
		UpdateColumn("version", version.Version).Error; err != nil {
		return err
	}

	return tx.Model(&models.Agent{}).
		Where("id = ?", demoSeedAgentID).
		UpdateColumns(map[string]any{"status": models.AgentStatusOnline, "last_seen": now}).Error
}

func seedDemoRepositories(ctx context.Context, tx *gorm.DB, createdBy string) error {
	now := time.Now()
	lastSynced := now.Add(-12 * time.Minute)
	pollingInterval := 5 * time.Minute

	repositories := []models.Repository{
		{
			Id:                                demoSeedRepositoryID,
			Name:                              demoSeedRepositoryName,
			Url:                               demoSeedRepositoryURL,
			Provider:                          models.GitHub,
			AuthMethod:                        models.AuthMethodNone,
			SyncType:                          models.SyncTypeManual,
			SyncStatus:                        models.SyncStatusSuccess,
			LastSyncedAt:                      &lastSynced,
			CreatedBy:                         createdBy,
			GitHubActionsOIDCAllowRepoSync:    true,
			GitHubActionsOIDCAllowImageSync:   true,
			GitHubActionsOIDCAllowedBranches:  []string{},
			GitHubActionsOIDCAllowedWorkflows: []string{},
			CommitSigningKeys:                 []string{},
		},
		{
			Id:                                demoSeedSignedRepositoryID,
			Name:                              demoSeedSignedRepositoryName,
			Url:                               demoSeedSignedRepositoryURL,
			Provider:                          models.GitHub,
			AuthMethod:                        models.AuthMethodNone,
			SyncType:                          models.SyncTypePolling,
			SyncStatus:                        models.SyncStatusSuccess,
			PollingInterval:                   &pollingInterval,
			LastSyncedAt:                      &lastSynced,
			CreatedBy:                         createdBy,
			GitHubActionsOIDCEnabled:          true,
			GitHubActionsOIDCAllowRepoSync:    true,
			GitHubActionsOIDCAllowImageSync:   true,
			GitHubActionsOIDCAllowedBranches:  []string{"main"},
			GitHubActionsOIDCAllowedWorkflows: []string{"deploy.yml"},
			RequireSignedCommits:              true,
			CommitSigningKeys:                 []string{demoSeedCommitSigningKey},
		},
	}

	for i := range repositories {
		if err := gorm.G[models.Repository](tx, clause.OnConflict{DoNothing: true}).Select("*").Create(ctx, &repositories[i]); err != nil {
			return err
		}
	}

	return nil
}

// The Monitoring Stack was rolled back automatically after its Grafana
// deployment became unhealthy; the Demo Web App can be rolled back by hand.
const (
	demoWebDeploymentCreated       = "demo-deployment-web-created"
	demoWebDeploymentImage         = "demo-deployment-web-image"
	demoWebDeploymentCurrent       = "demo-deployment-web-current"
	demoMonitoringDeploymentGood   = "demo-deployment-monitoring-prometheus"
	demoMonitoringPrometheusCommit = "5c0a8e2f91d3476b0a8e1d4c6f32b975e1a0d843"
	demoMonitoringRollbackAgo      = 46 * time.Minute
	demoMonitoringRollbackReason   = "health check failed: application was unhealthy for 30s after the deployment"
)

func seedDemoApplications(ctx context.Context, tx *gorm.DB) error {
	now := time.Now()
	syncedAt := now.Add(-12 * time.Minute)
	staleSyncedAt := now.Add(-3 * 24 * time.Hour)
	syncError := "failed to fetch compose file: remote: repository not found"
	syncSource := models.ApplicationEventSourceRepositoryPolling
	manualSource := models.ApplicationEventSourceManual
	webhookSecret := crypto.EncryptedString("demo-image-webhook-secret")
	webDeployment, monitoringDeployment := demoWebDeploymentCurrent, demoMonitoringDeploymentGood
	webReleaseAge := int64(24 * 60 * 60)
	rolledBackAt := now.Add(-demoMonitoringRollbackAgo)
	rolledBackCommit, rolledBackReason := demoMonitoringPrometheusCommit, demoMonitoringRollbackReason

	apps := []models.Application{
		{
			Id:                           "demo-app-web",
			Name:                         crypto.EncryptedString("Demo Web App"),
			NameHash:                     crypto.BlindIndex(models.NormalizeName("Demo Web App")),
			Icon:                         "globe",
			RepositoryId:                 demoSeedRepositoryID,
			AgentId:                      demoSeedAgentID,
			SyncStatus:                   models.Synced,
			HealthStatus:                 models.Healthy,
			Branch:                       "main",
			Commit:                       "3f9c2a7d41b86e05c1a9d7f3e2b4a60819cd5e77",
			CommitMessage:                "chore: Bump demo-app to 1.4.2",
			LastSyncedAt:                 &syncedAt,
			LastSyncSource:               &manualSource,
			Path:                         "docker-compose.yml",
			ComposeFile:                  crypto.EncryptedString(demoWebComposeFile),
			PreviousComposeFile:          crypto.EncryptedString(demoWebPreviousComposeFile),
			ImagePollEnabled:             true,
			ImagePollIntervalSeconds:     300,
			DeleteOldImages:              true,
			ImageWebhookSecret:           &webhookSecret,
			MinimumReleaseAgeSeconds:     &webReleaseAge,
			ReleaseAgeServiceOverrides:   map[string]int64{"web": 3 * 24 * 60 * 60},
			ManagedSettings:              demoWebManagedSettings,
			CurrentDeploymentId:          &webDeployment,
			RollbackEnabled:              true,
			RollbackOnDeployFailure:      true,
			RollbackOnUnhealthy:          true,
			RollbackHealthTimeoutSeconds: 300,
			RollbackPauseAutoSync:        true,
		},
		{
			Id:                           "demo-app-monitoring",
			Name:                         crypto.EncryptedString("Monitoring Stack"),
			NameHash:                     crypto.BlindIndex(models.NormalizeName("Monitoring Stack")),
			Icon:                         "chart-line",
			RepositoryId:                 demoSeedSignedRepositoryID,
			AgentId:                      demoSeedAgentID,
			SyncStatus:                   models.OutOfSync,
			HealthStatus:                 models.Healthy,
			Branch:                       "main",
			Commit:                       "b81e4c0a9d2f7365e1c48a0f6d93b27a5e04c1d8",
			CommitMessage:                "feat: Add Grafana to the monitoring stack",
			LastSyncedAt:                 &syncedAt,
			LastSyncError:                &rolledBackReason,
			LastSyncSource:               &syncSource,
			Path:                         "monitoring/compose.yml",
			ComposeFile:                  crypto.EncryptedString(demoMonitoringComposeFile),
			PreviousComposeFile:          crypto.EncryptedString(demoMonitoringPreviousComposeFile),
			ImagePollIntervalSeconds:     120,
			ReleaseAgeServiceOverrides:   map[string]int64{"grafana": 24 * 60 * 60},
			AutoUpdateDisabledServices:   []string{"prometheus"},
			CurrentDeploymentId:          &monitoringDeployment,
			RolledBackAt:                 &rolledBackAt,
			RolledBackCommit:             &rolledBackCommit,
			RolledBackReason:             &rolledBackReason,
			AutoSyncPaused:               true,
			RollbackEnabled:              true,
			RollbackOnDeployFailure:      true,
			RollbackOnUnhealthy:          true,
			RollbackHealthTimeoutSeconds: 300,
			RollbackPauseAutoSync:        true,
		},
		{
			Id:                       "demo-app-worker",
			Name:                     crypto.EncryptedString("Background Worker"),
			NameHash:                 crypto.BlindIndex(models.NormalizeName("Background Worker")),
			Icon:                     "box",
			RepositoryId:             demoSeedRepositoryID,
			AgentId:                  demoSeedAgentTwoID,
			SyncStatus:               models.UnknownSync,
			HealthStatus:             models.Stopped,
			Branch:                   "main",
			Commit:                   "a47d90e2c6b1583f0e9d4a7c21b65e8f03d9a4b6",
			CommitMessage:            "fix: Retry failed jobs with backoff",
			LastSyncedAt:             &staleSyncedAt,
			LastSyncError:            &syncError,
			LastSyncSource:           &syncSource,
			Path:                     "worker/compose.yml",
			ComposeFile:              crypto.EncryptedString(demoWorkerComposeFile),
			PreviousComposeFile:      crypto.EncryptedString(""),
			ImagePollIntervalSeconds: 120,
		},
	}

	for i := range apps {
		if err := gorm.G[models.Application](tx, clause.OnConflict{DoNothing: true}).Select("*").Create(ctx, &apps[i]); err != nil {
			return err
		}
	}

	return seedDemoDeployments(ctx, tx, now)
}

// seedDemoImageUpdates shows updates that wait for the minimum release age, and
// one of a service without automatic updates.
func seedDemoImageUpdates(ctx context.Context, tx *gorm.DB) error {
	now := time.Now().UTC()
	checkedAt := now.Add(-3 * time.Minute)
	webPushed := now.Add(-14 * time.Hour)
	webEligible := webPushed.Add(3 * 24 * time.Hour)
	grafanaSeen := now.Add(-5 * time.Hour)
	grafanaEligible := grafanaSeen.Add(24 * time.Hour)

	updates := []models.ApplicationImageUpdate{
		{
			ApplicationId:     "demo-app-web",
			Service:           "web",
			Image:             "ghcr.io/orcacd/demo-app:1.4.2",
			Status:            models.ImageUpdateWaiting,
			CurrentDigest:     "sha256:4b1f0c2a9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b",
			CurrentVersion:    "1.4.2",
			NewDigest:         "sha256:9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c9b8a7f6e5d4c3b2a1f0e9d8c",
			NewVersion:        "1.4.3",
			PushedAt:          &webPushed,
			EligibleAt:        &webEligible,
			MinimumAgeSeconds: 3 * 24 * 60 * 60,
			CheckedAt:         checkedAt,
		},
		// Its automatic updates are off, so it keeps its image.
		{
			ApplicationId:  "demo-app-monitoring",
			Service:        "prometheus",
			Image:          "prom/prometheus:v3.5.0",
			Status:         models.ImageUpdateAvailable,
			CurrentDigest:  "sha256:1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b",
			CurrentVersion: "3.5.0",
			NewDigest:      "sha256:5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a",
			NewVersion:     "3.5.1",
			Reason:         "automatic image updates are turned off for this service",
			CheckedAt:      checkedAt,
		},
		{
			ApplicationId:     "demo-app-monitoring",
			Service:           "grafana",
			Image:             "grafana/grafana:12.1.0",
			Status:            models.ImageUpdateWaiting,
			CurrentDigest:     "sha256:2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2c3d",
			CurrentVersion:    "12.1.0",
			NewDigest:         "sha256:3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2c3d4e",
			NewVersion:        "12.1.1",
			PushedAt:          &grafanaSeen,
			FirstSeen:         true,
			EligibleAt:        &grafanaEligible,
			MinimumAgeSeconds: 24 * 60 * 60,
			CheckedAt:         checkedAt,
		},
	}
	for i := range updates {
		if err := gorm.G[models.ApplicationImageUpdate](tx, clause.OnConflict{DoNothing: true}).Create(ctx, &updates[i]); err != nil {
			return err
		}
	}
	for _, appID := range []string{"demo-app-web", "demo-app-monitoring"} {
		check := models.ApplicationImageCheck{ApplicationId: appID, CheckedAt: &checkedAt}
		if err := gorm.G[models.ApplicationImageCheck](tx, clause.OnConflict{DoNothing: true}).Create(ctx, &check); err != nil {
			return err
		}
	}
	return nil
}

// seedDemoDeployments records what the applications ran, so their history
// offers rollbacks.
func seedDemoDeployments(ctx context.Context, tx *gorm.DB, now time.Time) error {
	deployment := func(id, appID, commit, message, composeFile string, ago time.Duration, images ...models.DeployedImage) models.ApplicationDeployment {
		deployedAt := now.Add(-ago)
		return models.ApplicationDeployment{
			Id:            id,
			ApplicationId: appID,
			Status:        models.DeploymentSucceeded,
			Commit:        commit,
			CommitMessage: message,
			ComposeFile:   crypto.EncryptedString(composeFile),
			Images:        images,
			DeployedAt:    &deployedAt,
		}
	}
	image := func(service, id, ref string) models.DeployedImage {
		return models.DeployedImage{Service: service, ImageId: "sha256:" + id, PinnedRef: ref + "@sha256:" + id}
	}
	deployments := []models.ApplicationDeployment{
		deployment(demoWebDeploymentCreated, "demo-app-web", "9d1e5b3a07c24f68a1e0d3b5c7f92a46e8b01d35", "feat: Initial demo-app release",
			demoWebPreviousComposeFile, 6*24*time.Hour,
			image("web", "4a1f0c9e8d7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c9b8a7f6e5d4c3b2a1f", "ghcr.io/orcacd/demo-app")),
		deployment(demoWebDeploymentImage, "demo-app-web", "9d1e5b3a07c24f68a1e0d3b5c7f92a46e8b01d35", "feat: Initial demo-app release",
			demoWebPreviousComposeFile, 2*24*time.Hour,
			image("web", "7c3e9a1b5d2f8064e1a7c3b9d5f2e8a04c6b1d7e3f9a5c2b8e4d0a6f1c7b3e9d", "ghcr.io/orcacd/demo-app")),
		deployment(demoWebDeploymentCurrent, "demo-app-web", "3f9c2a7d41b86e05c1a9d7f3e2b4a60819cd5e77", "chore: Bump demo-app to 1.4.2",
			demoWebComposeFile, 3*time.Hour,
			image("web", "b2d8f4a0c6e1937d5b2f8a4c0e6d1b7f3a9c5e2d8b4f0a6c1e7d3b9f5a2c8e4d", "ghcr.io/orcacd/demo-app")),
		deployment(demoMonitoringDeploymentGood, "demo-app-monitoring", demoMonitoringPrometheusCommit, "feat: Add Prometheus",
			demoMonitoringPreviousComposeFile, 4*24*time.Hour,
			image("prometheus", "e5a1c7d3b9f2084a6e1c7d3b9f5a2e8c4d0b6a1f7c3e9d5b2a8f4c0e6d1b7a3f", "prom/prometheus")),
	}
	for i := range deployments {
		if err := gorm.G[models.ApplicationDeployment](tx, clause.OnConflict{DoNothing: true}).Create(ctx, &deployments[i]); err != nil {
			return err
		}
	}
	return nil
}

type demoEvent struct {
	id            string
	applicationId string
	eventType     models.ApplicationEventType
	source        models.ApplicationEventSource
	status        models.ApplicationEventStatus
	actorUser     bool
	commitHash    string
	commitMessage string
	errorMessage  string
	deploymentId  string
	ago           time.Duration
	duration      time.Duration
}

func seedDemoApplicationEvents(ctx context.Context, tx *gorm.DB, actor *models.User) error {
	now := time.Now()

	events := []demoEvent{
		{
			id: "demo-event-web-created", applicationId: "demo-app-web",
			eventType: models.ApplicationEventDeployment, source: models.ApplicationEventSourceApplicationCreated,
			status: models.ApplicationEventSucceeded, actorUser: true,
			commitHash: "9d1e5b3a07c24f68a1e0d3b5c7f92a46e8b01d35", commitMessage: "feat: Initial demo-app release",
			deploymentId: demoWebDeploymentCreated,
			ago:          6 * 24 * time.Hour, duration: 14 * time.Second,
		},
		{
			id: "demo-event-web-image", applicationId: "demo-app-web",
			eventType: models.ApplicationEventImageUpdate, source: models.ApplicationEventSourceImagePolling,
			status:     models.ApplicationEventSucceeded,
			commitHash: "9d1e5b3a07c24f68a1e0d3b5c7f92a46e8b01d35", commitMessage: "feat: Initial demo-app release",
			deploymentId: demoWebDeploymentImage,
			ago:          2 * 24 * time.Hour, duration: 31 * time.Second,
		},
		{
			id: "demo-event-web-sync", applicationId: "demo-app-web",
			eventType: models.ApplicationEventCommitSync, source: models.ApplicationEventSourceRepositoryWebhook,
			status:     models.ApplicationEventSucceeded,
			commitHash: "3f9c2a7d41b86e05c1a9d7f3e2b4a60819cd5e77", commitMessage: "chore: Bump demo-app to 1.4.2",
			deploymentId: demoWebDeploymentCurrent,
			ago:          3 * time.Hour, duration: 9 * time.Second,
		},
		{
			id: "demo-event-web-nochange", applicationId: "demo-app-web",
			eventType: models.ApplicationEventCommitSync, source: models.ApplicationEventSourceManual,
			status: models.ApplicationEventNoChange, actorUser: true,
			commitHash: "3f9c2a7d41b86e05c1a9d7f3e2b4a60819cd5e77", commitMessage: "chore: Bump demo-app to 1.4.2",
			ago: 12 * time.Minute, duration: 2 * time.Second,
		},
		{
			id: "demo-event-monitoring-created", applicationId: "demo-app-monitoring",
			eventType: models.ApplicationEventDeployment, source: models.ApplicationEventSourceApplicationCreated,
			status: models.ApplicationEventSucceeded, actorUser: true,
			commitHash: demoMonitoringPrometheusCommit, commitMessage: "feat: Add Prometheus",
			deploymentId: demoMonitoringDeploymentGood,
			ago:          4 * 24 * time.Hour, duration: 22 * time.Second,
		},
		{
			id: "demo-event-monitoring-deploy", applicationId: "demo-app-monitoring",
			eventType: models.ApplicationEventDeployment, source: models.ApplicationEventSourceGitHubActions,
			status:       models.ApplicationEventFailed,
			commitHash:   "b81e4c0a9d2f7365e1c48a0f6d93b27a5e04c1d8",
			errorMessage: demoMonitoringRollbackReason,
			ago:          47 * time.Minute, duration: 41 * time.Second,
			commitMessage: "feat: Add Grafana to the monitoring stack",
		},
		{
			id: "demo-event-monitoring-rollback", applicationId: "demo-app-monitoring",
			eventType: models.ApplicationEventRollback, source: models.ApplicationEventSourceHealthCheck,
			status:     models.ApplicationEventSucceeded,
			commitHash: demoMonitoringPrometheusCommit, commitMessage: "feat: Add Prometheus",
			deploymentId: demoMonitoringDeploymentGood,
			ago:          demoMonitoringRollbackAgo, duration: 12 * time.Second,
		},
		{
			id: "demo-event-worker-sync", applicationId: "demo-app-worker",
			eventType: models.ApplicationEventCommitSync, source: models.ApplicationEventSourceRepositoryPolling,
			status:       models.ApplicationEventFailed,
			errorMessage: "failed to fetch compose file: remote: repository not found",
			ago:          3 * 24 * time.Hour, duration: 3 * time.Second,
		},
	}

	for i := range events {
		e := events[i]
		createdAt := now.Add(-e.ago)
		completedAt := createdAt.Add(e.duration)

		event := models.ApplicationEvent{
			Id:            e.id,
			ApplicationId: e.applicationId,
			Type:          e.eventType,
			Source:        e.source,
			Status:        e.status,
			CompletedAt:   &completedAt,
		}
		if e.actorUser {
			event.ActorUserId = &actor.Id
			event.ActorName = &actor.Name
		}
		if e.commitHash != "" {
			event.CommitHash = &e.commitHash
		}
		if e.commitMessage != "" {
			event.CommitMessage = &e.commitMessage
		}
		if e.errorMessage != "" {
			event.ErrorMessage = &e.errorMessage
		}
		if e.deploymentId != "" {
			event.DeploymentId = &e.deploymentId
		}

		if err := gorm.G[models.ApplicationEvent](tx, clause.OnConflict{DoNothing: true}).Create(ctx, &event); err != nil {
			return err
		}

		// BeforeCreate stamps the current time, so backdate to spread the history out
		if err := tx.Model(&models.ApplicationEvent{}).
			Where("id = ?", e.id).
			UpdateColumns(map[string]any{"created_at": createdAt, "updated_at": completedAt}).Error; err != nil {
			return err
		}
	}

	return nil
}

func seedDemoNotifications(ctx context.Context, tx *gorm.DB) error {
	notifications := []models.Notification{
		{
			Id:              "demo-notification-discord",
			Name:            crypto.EncryptedString("Team Discord"),
			Enabled:         true,
			AllApplications: true,
			AllAgents:       true,
			AllRepositories: true,
			Events: []models.NotificationEvent{
				models.NotificationEventDeploymentSucceeded,
				models.NotificationEventDeploymentFailed,
				models.NotificationEventAgentOffline,
				models.NotificationEventAgentOnline,
			},
			Status: models.NotificationStatusSuccess,
			Type:   models.NotificationTypeDiscord,
			Config: crypto.EncryptedString(`{"token":"demo-token","webhookId":"123456789012345678"}`),
		},
		{
			Id:              "demo-notification-slack",
			Name:            crypto.EncryptedString("Slack alerts"),
			Enabled:         true,
			AllApplications: true,
			AllRepositories: true,
			Events: []models.NotificationEvent{
				models.NotificationEventSyncFailed,
				models.NotificationEventHealthUnhealthy,
				models.NotificationEventHealthRecovered,
				models.NotificationEventRepositorySyncFailed,
			},
			Status: models.NotificationStatusError,
			Type:   models.NotificationTypeSlack,
			Config: crypto.EncryptedString(`{"webhookUrl":"https://hooks.slack.com/services/T00000000/B00000000/XXXXXXXXXXXXXXXXXXXXXXXX"}`),
		},
	}

	for i := range notifications {
		if err := gorm.G[models.Notification](tx, clause.OnConflict{DoNothing: true}).Select("*").Create(ctx, &notifications[i]); err != nil {
			return err
		}
	}

	return nil
}

const demoSeedAPITokenID = "demo-api-token-github" //nolint:gosec // record id, not a credential

func seedDemoAPITokens(ctx context.Context, tx *gorm.DB) error {
	now := time.Now()
	day := 24 * time.Hour

	tokens := []struct {
		id        string
		userId    string
		name      string
		prefix    string
		scopes    []models.APITokenScope
		createdAt time.Duration
		expiresIn time.Duration
		lastUsed  time.Duration
	}{
		{demoSeedAPITokenID, demoSeedUserID, "GitHub Actions", "orca_Gh7aQ2xP", []models.APITokenScope{
			models.NewAPITokenScope(models.ResourceApplication, models.ActionRead),
			models.NewAPITokenScope(models.ResourceApplication, models.ActionDeploy),
		}, 20 * day, 70 * day, 3 * time.Hour},
		{"demo-api-token-backup", demoSeedUserID, "Backup script", "orca_Bk2mW9cL", []models.APITokenScope{
			models.APITokenScopeAdmin,
		}, 2 * day, 5 * day, 0},
		{"demo-api-token-old", demoSeedUserID, "Old deploy script", "orca_Od5rT1vN", []models.APITokenScope{
			models.NewAPITokenScope(models.ResourceApplication, models.ActionDeploy),
		}, 40 * day, -10 * day, 12 * day},
		{"demo-api-token-grafana", demoSeedMemberID, "Grafana", "orca_Gf8sK4yH", []models.APITokenScope{
			models.NewAPITokenScope(models.ResourceApplication, models.ActionRead),
			models.NewAPITokenScope(models.ResourceAgent, models.ActionRead),
		}, 9 * day, 355 * day, 15 * time.Minute},
	}

	for _, t := range tokens {
		token := models.APIToken{
			Id:     t.id,
			UserId: t.userId,
			Name:   t.name,
			// Not a well-formed token, so no request can authenticate with it
			TokenHash: apitoken.Hash("demo:" + t.id),
			Prefix:    t.prefix,
			Scopes:    t.scopes,
			ExpiresAt: now.Add(t.expiresIn),
		}
		if err := gorm.G[models.APIToken](tx, clause.OnConflict{DoNothing: true}).Create(ctx, &token); err != nil {
			return err
		}

		// Moved on every start, so the tokens neither expire nor age
		var lastUsedAt *time.Time
		if t.lastUsed > 0 {
			used := now.Add(-t.lastUsed)
			lastUsedAt = &used
		}
		createdAt := now.Add(-t.createdAt)
		if err := tx.Model(&models.APIToken{}).
			Where("id = ?", t.id).
			UpdateColumns(map[string]any{
				"created_at":   createdAt,
				"updated_at":   createdAt,
				"expires_at":   now.Add(t.expiresIn),
				"last_used_at": lastUsedAt,
			}).Error; err != nil {
			return err
		}
	}

	return nil
}

func seedDemoAuditLogs(ctx context.Context, tx *gorm.DB, userID string) error {
	now := time.Now()

	entries := []struct {
		id         string
		eventType  string
		targetType string
		targetId   string
		ago        time.Duration
	}{
		{"demo-audit-agent", "created", "agent", demoSeedAgentID, 7 * 24 * time.Hour},
		{"demo-audit-repository", "created", "repository", demoSeedRepositoryID, 6*24*time.Hour + 2*time.Hour},
		{"demo-audit-application", "created", "application", "demo-app-web", 6 * 24 * time.Hour},
		{"demo-audit-signed-repository", "created", "repository", demoSeedSignedRepositoryID, 4*24*time.Hour + time.Hour},
		{"demo-audit-monitoring", "created", "application", "demo-app-monitoring", 4 * 24 * time.Hour},
		{"demo-audit-webhook", "enabled-image-webhook", "application", "demo-app-web", 2 * 24 * time.Hour},
		{"demo-audit-user", "created", "user", demoSeedMemberID, 24 * time.Hour},
		{"demo-audit-api-token", "created", "api-token", demoSeedAPITokenID, 20 * 24 * time.Hour},
		{"demo-audit-api-token-used", "first-used-api-token", "api-token", demoSeedAPITokenID, 20*24*time.Hour - time.Hour},
	}

	for i := range entries {
		e := entries[i]
		userId := userID
		targetId := e.targetId
		entry := models.AuditLog{
			Id:         e.id,
			UserId:     &userId,
			EventType:  e.eventType,
			TargetType: e.targetType,
			TargetId:   &targetId,
		}
		// The first use of a token is made with the token itself
		if e.eventType == "first-used-api-token" {
			entry.APITokenId = &targetId
		}
		if err := gorm.G[models.AuditLog](tx, clause.OnConflict{DoNothing: true}).Create(ctx, &entry); err != nil {
			return err
		}

		createdAt := now.Add(-e.ago)
		if err := tx.Model(&models.AuditLog{}).
			Where("id = ?", e.id).
			UpdateColumns(map[string]any{"created_at": createdAt, "updated_at": createdAt}).Error; err != nil {
			return err
		}
	}

	return nil
}
