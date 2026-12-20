package applications

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/composeconfig"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

const composeWithoutConfig = "services:\n  app:\n    image: myimage:1.0\n"

func runComposeSync(t *testing.T, app models.Application, compose string) *stubDeployer {
	t.Helper()
	stub := &stubDeployer{}
	prev := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = stub
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = prev })

	repo, err := gorm.G[models.Repository](db.DB).Where("id = ?", app.RepositoryId).First(t.Context())
	if err != nil {
		t.Fatalf("load repository: %v", err)
	}
	nop := zerolog.Nop()
	processSyncJob(t.Context(), syncJob{
		Application:        app,
		Repository:         repo,
		RepositoryProvider: &mockProvider{fileContent: compose},
		Commit:             "newsha",
		CommitMessage:      "new commit",
		Origin:             SyncOrigin{Source: models.ApplicationEventSourceManual},
	}, &nop)
	return stub
}

func loadApp(t *testing.T, id string) models.Application {
	t.Helper()
	app, err := gorm.G[models.Application](db.DB).Where("id = ?", id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	return app
}

func TestProcessSyncJob_ComposeConfig_AppliedBeforeDeploy(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, seedRepo(t).Id, seedAgent(t).Id, composeWithoutConfig)
	compose := "x-orcacd:\n  icon: rocket\n  rollback:\n    enabled: true\n    health-timeout: 2m\n" +
		strings.Replace(composeWithoutConfig, "1.0", "2.0", 1)

	stub := runComposeSync(t, app, compose)

	if !stub.called {
		t.Fatal("expected a deployment")
	}
	if !stub.app.RollbackEnabled || stub.app.RollbackHealthTimeoutSeconds != 120 {
		t.Errorf("expected the deployment to use the rollback settings of the compose file, got %+v", stub.app)
	}
	updated := loadApp(t, app.Id)
	if updated.Icon != "rocket" || !updated.RollbackEnabled || updated.RollbackHealthTimeoutSeconds != 120 {
		t.Errorf("expected the settings to be saved, got %+v", updated)
	}
	want := []string{composeconfig.SettingIcon, composeconfig.SettingRollbackEnabled, composeconfig.SettingRollbackHealthTimeout}
	if !slices.Equal(updated.ManagedSettings, want) {
		t.Errorf("ManagedSettings = %v, want %v", updated.ManagedSettings, want)
	}
	if updated.ComposeFile.String() != compose || updated.Commit != "newsha" {
		t.Errorf("expected the compose file and commit to be saved, got %q at %s", updated.ComposeFile.String(), updated.Commit)
	}
}

// seedSyncedApp seeds an application with composeWithoutConfig whose last
// deployment succeeded.
func seedSyncedApp(t *testing.T) models.Application {
	t.Helper()
	app := seedApp(t, seedRepo(t).Id, seedAgent(t).Id, composeWithoutConfig)
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Updates(t.Context(), models.Application{SyncStatus: models.Synced}); err != nil {
		t.Fatal(err)
	}
	return loadApp(t, app.Id)
}

func TestProcessSyncJob_ComposeConfig_OnlySettingsChangedDoesNotDeploy(t *testing.T) {
	setupTestDB(t)
	app := seedSyncedApp(t)
	compose := "x-orcacd:\n  delete-old-images: true\n\n" + composeWithoutConfig

	stub := runComposeSync(t, app, compose)

	if stub.called {
		t.Error("expected no deployment when only x-orcacd changed")
	}
	updated := loadApp(t, app.Id)
	if !updated.DeleteOldImages || !slices.Equal(updated.ManagedSettings, []string{composeconfig.SettingDeleteOldImages}) {
		t.Errorf("expected the settings to be applied, got %+v", updated)
	}
	if updated.ComposeFile.String() != compose || updated.PreviousComposeFile.String() != composeWithoutConfig {
		t.Errorf("expected the new compose file to be saved, got %q", updated.ComposeFile.String())
	}
	if updated.SyncStatus != models.Synced || updated.Commit != "newsha" {
		t.Errorf("expected the application to be synced at the new commit, got %s at %s", updated.SyncStatus, updated.Commit)
	}
	events := loadAppEvents(t, app.Id)
	if len(events) != 1 || events[0].Status != models.ApplicationEventNoChange {
		t.Errorf("expected one no-change event, got %+v", events)
	}
}

func TestProcessSyncJob_ComposeConfig_SettingsAndAdditionalFileChangeDeploys(t *testing.T) {
	setupTestDB(t)
	app := seedSyncedApp(t)
	app.AdditionalFilePaths = []string{"conf/site.txt"}
	bundle, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"conf/site.txt": []byte("old")})
	if err != nil {
		t.Fatal(err)
	}
	app.AdditionalFiles = bundle
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("AdditionalFilePaths", "AdditionalFiles").Updates(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	repo, err := gorm.G[models.Repository](db.DB).Where("id = ?", app.RepositoryId).First(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	stub := &stubDeployer{}
	prev := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = stub
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = prev })
	nop := zerolog.Nop()
	provider := &fileSyncProvider{contentByPath: map[string]string{
		app.Path:        "x-orcacd:\n  delete-old-images: true\n" + composeWithoutConfig,
		"conf/site.txt": "new",
	}}
	processSyncJob(t.Context(), syncJob{
		Application: app, Repository: repo, RepositoryProvider: provider,
		Commit: "settings-and-file", Origin: SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling},
	}, &nop)

	if !stub.called || !stub.app.DeleteOldImages {
		t.Fatalf("expected a deployment with delete-old-images enabled, got called=%v enabled=%v", stub.called, stub.app.DeleteOldImages)
	}
	files, err := models.DecodeDeploymentFiles(stub.app.AdditionalFiles)
	if err != nil || string(files["conf/site.txt"]) != "new" {
		t.Fatalf("expected deployment to use the new additional file, got %v (%v)", files, err)
	}
}

func TestProcessSyncJob_ComposeConfig_UnchangedFileStillApplies(t *testing.T) {
	setupTestDB(t)
	// An application created before x-orcacd existed has the settings in its
	// file without having applied them.
	compose := "x-orcacd:\n  rollback: true\n" + composeWithoutConfig
	app := seedApp(t, seedRepo(t).Id, seedAgent(t).Id, compose)

	stub := runComposeSync(t, app, compose)

	if stub.called {
		t.Error("expected no deployment for an unchanged compose file")
	}
	if updated := loadApp(t, app.Id); !updated.RollbackEnabled {
		t.Errorf("expected rollback to be enabled, got %+v", updated)
	}
}

func TestProcessSyncJob_ComposeConfig_RemovedSettingGoesBackToDefault(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, seedRepo(t).Id, seedAgent(t).Id, composeWithoutConfig)
	runComposeSync(t, app, "x-orcacd:\n  delete-old-images: true\n"+composeWithoutConfig)

	runComposeSync(t, loadApp(t, app.Id), composeWithoutConfig)

	updated := loadApp(t, app.Id)
	if updated.DeleteOldImages || len(updated.ManagedSettings) != 0 {
		t.Errorf("expected delete-old-images to go back to its default, got %+v", updated)
	}
}

func TestProcessSyncJob_ComposeConfig_InvalidFailsSync(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, seedRepo(t).Id, seedAgent(t).Id, composeWithoutConfig)

	stub := runComposeSync(t, app, "x-orcacd:\n  rollback:\n    health-timeout: 2h\n"+composeWithoutConfig)

	if stub.called {
		t.Error("expected no deployment for an invalid x-orcacd")
	}
	updated := loadApp(t, app.Id)
	if updated.SyncStatus != models.OutOfSync || updated.LastSyncError == nil ||
		!strings.Contains(*updated.LastSyncError, "x-orcacd.rollback.health-timeout: must be at most 1h") {
		t.Errorf("expected the sync to fail with the x-orcacd error, got %s %v", updated.SyncStatus, updated.LastSyncError)
	}
	if updated.Commit != app.Commit || updated.ComposeFile.String() != composeWithoutConfig {
		t.Error("expected the commit and compose file to stay unchanged")
	}
	events := loadAppEvents(t, app.Id)
	if len(events) != 1 || events[0].Status != models.ApplicationEventFailed {
		t.Errorf("expected one failed event, got %+v", events)
	}
}

func TestProcessSyncJob_ComposeConfig_OnlySettingsChangedDeploysWhenOutOfSync(t *testing.T) {
	setupTestDB(t)
	// The last deployment failed, so a commit that only changes x-orcacd
	// must not mark the application synced without deploying.
	app := seedApp(t, seedRepo(t).Id, seedAgent(t).Id, composeWithoutConfig)
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Updates(t.Context(), models.Application{SyncStatus: models.OutOfSync}); err != nil {
		t.Fatal(err)
	}

	stub := runComposeSync(t, loadApp(t, app.Id), "x-orcacd:\n  delete-old-images: true\n"+composeWithoutConfig)

	if !stub.called {
		t.Error("expected a deployment")
	}
}

func TestProcessSyncJob_ComposeConfig_KeepsChangesMadeWhileQueued(t *testing.T) {
	setupTestDB(t)
	app := seedSyncedApp(t)
	// The icon changes through the API after the job was queued.
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Updates(t.Context(), models.Application{Icon: "rocket"}); err != nil {
		t.Fatal(err)
	}

	runComposeSync(t, app, "x-orcacd:\n  delete-old-images: true\n"+composeWithoutConfig)

	if updated := loadApp(t, app.Id); updated.Icon != "rocket" || !updated.DeleteOldImages {
		t.Errorf("expected the icon from the API and the setting from x-orcacd, got %q and %v", updated.Icon, updated.DeleteOldImages)
	}
}

func TestProcessSyncJob_ComposeConfig_InvalidCommitFailsOncePerPoll(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, seedRepo(t).Id, seedAgent(t).Id, composeWithoutConfig)
	repo, err := gorm.G[models.Repository](db.DB).Where("id = ?", app.RepositoryId).First(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	nop := zerolog.Nop()
	poll := func() {
		processSyncJob(t.Context(), syncJob{
			Application:        app,
			Repository:         repo,
			RepositoryProvider: &mockProvider{fileContent: "x-orcacd:\n  sync: auto\n" + composeWithoutConfig},
			Commit:             "badsha",
			Origin:             SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling},
		}, &nop)
	}

	poll()
	poll()

	if events := loadAppEvents(t, app.Id); len(events) != 1 {
		t.Errorf("expected one failed event for the invalid commit, got %d", len(events))
	}
}

func TestProcessSyncJob_ComposeConfig_ServiceReleaseAgeDoesNotDeploy(t *testing.T) {
	setupTestDB(t)
	app := seedSyncedApp(t)

	stub := runComposeSync(t, app, "services:\n  app:\n    image: myimage:1.0\n    x-orcacd:\n      release-age: 2h\n")

	if stub.called {
		t.Error("expected no deployment when only x-orcacd of a service changed")
	}
	if got := loadApp(t, app.Id).ReleaseAgeServiceOverrides["app"]; got != 7200 {
		t.Errorf("expected the release age of app to be saved, got %d", got)
	}
}

func TestProcessSyncJob_ComposeConfig_KeepsServiceReleaseAgesSetWhileQueued(t *testing.T) {
	setupTestDB(t)
	app := seedSyncedApp(t)
	// The release age of web changes through the API after the job was queued.
	if err := db.DB.Model(&models.Application{}).Where("id = ?", app.Id).
		Update("release_age_service_overrides", `{"web":3600}`).Error; err != nil {
		t.Fatal(err)
	}

	runComposeSync(t, app, "services:\n  app:\n    image: myimage:1.0\n    x-orcacd:\n      release-age: 2h\n")

	want := map[string]int64{"web": 3600, "app": 7200}
	if got := loadApp(t, app.Id).ReleaseAgeServiceOverrides; !maps.Equal(got, want) {
		t.Errorf("ReleaseAgeServiceOverrides = %v, want %v", got, want)
	}
}

// A job queued before another one deployed must compare its file with the one
// deployed now, not the one stored when it was queued.
func TestProcessSyncJob_ComposeConfig_ComparesWithFileDeployedWhileQueued(t *testing.T) {
	setupTestDB(t)
	app := seedSyncedApp(t)
	deployed := strings.Replace(composeWithoutConfig, "1.0", "2.0", 1)
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Updates(t.Context(), models.Application{ComposeFile: crypto.EncryptedString(deployed)}); err != nil {
		t.Fatal(err)
	}

	stub := runComposeSync(t, app, composeWithoutConfig)

	if !stub.called {
		t.Fatal("expected a deployment, as the file differs from the one deployed meanwhile")
	}
	if got := loadApp(t, app.Id).PreviousComposeFile.String(); got != deployed {
		t.Errorf("PreviousComposeFile = %q, want the file deployed meanwhile", got)
	}
}

// A release age from x-orcacd checks the image updates waiting for it again,
// as the API handlers do.
func TestProcessSyncJob_ComposeConfig_ReleaseAgeRechecksWaitingImages(t *testing.T) {
	setupTestDB(t)
	if err := db.DB.AutoMigrate(&models.ApplicationImageUpdate{}); err != nil {
		t.Fatalf("migrate image updates: %v", err)
	}
	app, client := seedConnectedApp(t)
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Updates(t.Context(), models.Application{SyncStatus: models.Synced}); err != nil {
		t.Fatal(err)
	}
	seedWaitingImageUpdate(t, app.Id, "app", "ghcr.io/org/app:1.0")

	runComposeSync(t, loadApp(t, app.Id), "x-orcacd:\n  release-age:\n    minimum: 1h\nservices: {}\n")

	deadline := time.After(2 * time.Second)
	for {
		select {
		case msg := <-client.Send:
			if req := msg.GetPullImagesRequest(); req != nil {
				if !slices.Equal(req.WebhookImages, []string{"ghcr.io/org/app:1.0"}) {
					t.Errorf("pulled images = %v, want the waiting image", req.WebhookImages)
				}
				return
			}
		case <-deadline:
			t.Fatal("expected the waiting image to be pulled again")
		}
	}
}

func TestProcessSyncJob_ComposeConfig_OffKeepsSettings(t *testing.T) {
	setupTestDB(t)
	app := seedSyncedApp(t)
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Update(t.Context(), "compose_settings_disabled", true); err != nil {
		t.Fatal(err)
	}

	stub := runComposeSync(t, app, "x-orcacd:\n  icon: rocket\n  sync: auto\n\n"+composeWithoutConfig)

	if stub.called {
		t.Error("expected no deployment when only x-orcacd changed")
	}
	updated := loadApp(t, app.Id)
	if updated.Icon == "rocket" || len(updated.ManagedSettings) != 0 || updated.LastSyncError == nil || *updated.LastSyncError != "" {
		t.Errorf("expected x-orcacd to be ignored, got %+v", updated)
	}
}

// A sync that read the services without automatic image updates before a
// request changed them doesn't overwrite that change.
func TestKeepAutoUpdates_FailsWhenChangedDuringSync(t *testing.T) {
	setupTestDB(t)
	app := seedSyncedApp(t)
	if err := db.DB.Model(&models.Application{}).Where("id = ?", app.Id).
		Update("auto_update_disabled_services", `["web"]`).Error; err != nil {
		t.Fatal(err)
	}
	nop := zerolog.Nop()
	columns := []string{"AutoUpdateDisabledServices"}

	synced := loadApp(t, app.Id)
	synced.AutoUpdateDisabledServices = []string{"db"}
	source := keepAutoUpdates(syncSource(app), nil, columns)
	if err := saveApplication(t.Context(), source, &synced, columns, &nop); !errors.Is(err, errSettingsChangedDuringSync) {
		t.Fatalf("saveApplication() = %v, want errSettingsChangedDuringSync", err)
	}
	if got := loadApp(t, app.Id).AutoUpdateDisabledServices; !slices.Equal(got, []string{"web"}) {
		t.Errorf("AutoUpdateDisabledServices = %v, want [web]", got)
	}

	synced.AutoUpdateDisabledServices = []string{"db", "web"}
	source = keepAutoUpdates(syncSource(app), []string{"web"}, columns)
	if err := saveApplication(t.Context(), source, &synced, columns, &nop); err != nil {
		t.Fatalf("saveApplication() = %v", err)
	}
	if got := loadApp(t, app.Id).AutoUpdateDisabledServices; !slices.Equal(got, []string{"db", "web"}) {
		t.Errorf("AutoUpdateDisabledServices = %v, want [db web]", got)
	}
}
