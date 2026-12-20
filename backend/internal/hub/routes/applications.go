package routes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	hubApplications "github.com/OrcaCD/orca-cd/internal/hub/applications"
	"github.com/OrcaCD/orca-cd/internal/hub/composeconfig"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/repositories"
	"github.com/OrcaCD/orca-cd/internal/hub/restapi"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/OrcaCD/orca-cd/internal/shared/composewarnings"
	sharedutils "github.com/OrcaCD/orca-cd/internal/shared/utils"
	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const defaultApplicationIcon = "box"

// agentDeleteTimeout matches the agent's compose-down timeout (deploymentTimeout)
// so the hub waits for teardown to finish instead of timing out early and
// leaving its record out of sync with the agent.
const agentDeleteTimeout = 5 * time.Minute

func validImagePollInterval(enabled bool, seconds int64) bool {
	if seconds > models.MaxImagePollIntervalSeconds {
		return false
	}
	if enabled {
		return seconds >= models.MinImagePollIntervalSeconds
	}
	return seconds >= 0
}

type createApplicationRequest struct {
	Name                     string   `json:"name" required:"true" minLength:"1"`
	Icon                     string   `json:"icon" maxLength:"128"`
	RepositoryId             string   `json:"repositoryId" required:"true" minLength:"1"`
	AgentId                  string   `json:"agentId" required:"true" minLength:"1"`
	Branch                   string   `json:"branch" required:"true" minLength:"1"`
	Path                     string   `json:"path" required:"true" minLength:"1" doc:"The path of the compose file in the repository"`
	AdditionalFilePaths      []string `json:"additionalFilePaths,omitempty" maxItems:"64" doc:"Repository file paths under the Compose file directory"`
	ImagePollEnabled         bool     `json:"imagePollEnabled"`
	ImagePollIntervalSeconds int64    `json:"imagePollIntervalSeconds" doc:"At least 60 when image polling is enabled, at most 30 days"`
	DeleteOldImages          bool     `json:"deleteOldImages"`
	ComposeSettingsEnabled   *bool    `json:"composeSettingsEnabled,omitempty" doc:"Whether x-orcacd in the compose file applies to the application. Leave it out to keep it, it is on for a new application."`
}

type updateApplicationRequest struct {
	Name                     string    `json:"name" required:"true" minLength:"1"`
	Icon                     string    `json:"icon" maxLength:"128" doc:"Leave it out to keep the icon"`
	RepositoryId             string    `json:"repositoryId" required:"true" minLength:"1"`
	AgentId                  string    `json:"agentId" required:"true" minLength:"1"`
	Branch                   string    `json:"branch" required:"true" minLength:"1"`
	Path                     string    `json:"path" required:"true" minLength:"1" doc:"The path of the compose file in the repository"`
	AdditionalFilePaths      *[]string `json:"additionalFilePaths,omitempty" maxItems:"64" doc:"Repository file paths under the Compose file directory. Omit to keep the selection. Send an empty array to clear it."`
	ImagePollEnabled         bool      `json:"imagePollEnabled"`
	ImagePollIntervalSeconds int64     `json:"imagePollIntervalSeconds" doc:"At least 60 when image polling is enabled, at most 30 days"`
	DeleteOldImages          bool      `json:"deleteOldImages"`
	ComposeSettingsEnabled   *bool     `json:"composeSettingsEnabled,omitempty" doc:"Whether x-orcacd in the compose file applies to the application. Leave it out to keep it, it is on for a new application."`
}

type applicationListResponse struct {
	Id               string  `json:"id" required:"true"`
	Icon             string  `json:"icon" required:"true"`
	Name             string  `json:"name" required:"true"`
	HealthStatus     string  `json:"healthStatus" required:"true"`
	SyncStatus       string  `json:"syncStatus" required:"true"`
	CatchUpPending   bool    `json:"catchUpPending" required:"true" doc:"Set when the latest desired revision is waiting for an offline agent to reconnect"`
	Branch           string  `json:"branch" required:"true"`
	Commit           string  `json:"commit" required:"true"`
	LastSyncedAt     *string `json:"lastSyncedAt" required:"true" nullable:"true" format:"date-time"`
	Path             string  `json:"path" required:"true"`
	LastSyncError    *string `json:"lastSyncError,omitempty"`
	AgentId          string  `json:"agentId" required:"true"`
	AgentName        string  `json:"agentName" required:"true"`
	AgentStatus      string  `json:"agentStatus" required:"true" enum:"online,offline,error"`
	RepositoryId     string  `json:"repositoryId" required:"true"`
	RolledBackAt     *string `json:"rolledBackAt" required:"true" nullable:"true" format:"date-time" doc:"Set while the application runs a deployment it was rolled back to"`
	RolledBackCommit *string `json:"rolledBackCommit" required:"true" nullable:"true"`
	RepositoryName   string  `json:"repositoryName" required:"true"`
}

type applicationResponse struct {
	Id                           string                    `json:"id" required:"true"`
	Icon                         string                    `json:"icon" required:"true"`
	Name                         string                    `json:"name" required:"true"`
	RepositoryId                 string                    `json:"repositoryId" required:"true"`
	RepositoryName               string                    `json:"repositoryName" required:"true"`
	RepositoryUrl                string                    `json:"repositoryUrl" required:"true"`
	RepositorySyncType           string                    `json:"repositorySyncType" required:"true"`
	AgentId                      string                    `json:"agentId" required:"true"`
	AgentName                    string                    `json:"agentName" required:"true"`
	AgentStatus                  string                    `json:"agentStatus" required:"true" enum:"online,offline,error"`
	SyncStatus                   string                    `json:"syncStatus" required:"true"`
	CatchUpPending               bool                      `json:"catchUpPending" required:"true" doc:"Set when the latest desired revision is waiting for an offline agent to reconnect"`
	HealthStatus                 string                    `json:"healthStatus" required:"true"`
	Branch                       string                    `json:"branch" required:"true"`
	Commit                       string                    `json:"commit" required:"true"`
	CommitMessage                string                    `json:"commitMessage" required:"true"`
	LastSyncedAt                 *string                   `json:"lastSyncedAt" required:"true" nullable:"true" format:"date-time"`
	LastSyncError                *string                   `json:"lastSyncError,omitempty"`
	LastSyncSource               *string                   `json:"lastSyncSource,omitempty" doc:"What triggered the last sync"`
	Path                         string                    `json:"path" required:"true"`
	CreatedAt                    string                    `json:"createdAt" required:"true" format:"date-time"`
	UpdatedAt                    string                    `json:"updatedAt" required:"true" format:"date-time"`
	AdditionalFilePaths          []string                  `json:"additionalFilePaths" required:"true"`
	ComposeFile                  string                    `json:"composeFile" required:"true"`
	PreviousComposeFile          string                    `json:"previousComposeFile,omitempty" doc:"The compose file before the last change of the application"`
	ImagePollEnabled             bool                      `json:"imagePollEnabled" required:"true"`
	ImagePollIntervalSeconds     int64                     `json:"imagePollIntervalSeconds" required:"true"`
	DeleteOldImages              bool                      `json:"deleteOldImages" required:"true"`
	CurrentDeploymentId          *string                   `json:"currentDeploymentId" required:"true" nullable:"true"`
	RolledBackAt                 *string                   `json:"rolledBackAt" required:"true" nullable:"true" format:"date-time" doc:"Set while the application runs a deployment it was rolled back to"`
	RolledBackCommit             *string                   `json:"rolledBackCommit" required:"true" nullable:"true"`
	RolledBackReason             *string                   `json:"rolledBackReason" required:"true" nullable:"true"`
	AutoSyncPaused               bool                      `json:"autoSyncPaused" required:"true" doc:"Automatic syncs are paused after a rollback until they are resumed"`
	Rollback                     rollbackSettingsResponse  `json:"rollback" required:"true"`
	ReleaseAge                   releaseAgeSettings        `json:"releaseAge" required:"true"`
	AutoUpdate                   autoUpdateSettings        `json:"autoUpdate" required:"true"`
	ImageWebhookEnabled          bool                      `json:"imageWebhookEnabled" required:"true"`
	ImageWebhookUrl              *string                   `json:"imageWebhookUrl,omitempty"`
	Warnings                     []composewarnings.Warning `json:"warnings" required:"true" doc:"Problems found in the compose file"`
	ManagedSettings              []string                  `json:"managedSettings" required:"true" nullable:"false" doc:"Settings that come from x-orcacd in the compose file, by field path like rollback.enabled. They can't be changed through the API."`
	ComposeSettingsEnabled       bool                      `json:"composeSettingsEnabled" required:"true" doc:"Whether x-orcacd in the compose file applies to the application"`
	ComposeSettingsDisabledByHub bool                      `json:"composeSettingsDisabledByHub" required:"true" doc:"x-orcacd is turned off for every application by DISABLE_COMPOSE_SETTINGS on the hub"`
}

type rollbackSettingsResponse struct {
	Enabled              bool  `json:"enabled" required:"true"`
	OnDeployFailure      bool  `json:"onDeployFailure" required:"true"`
	OnUnhealthy          bool  `json:"onUnhealthy" required:"true"`
	HealthTimeoutSeconds int64 `json:"healthTimeoutSeconds" required:"true" doc:"How long a deployment may take to become healthy"`
	PauseAutoSync        bool  `json:"pauseAutoSync" required:"true" doc:"Whether automatic syncs are paused after a rollback"`
}

type applicationOutput struct {
	Body applicationResponse
}

var ListApplicationsHandler = restapi.Handler(huma.Operation{
	OperationID: "list-applications",
	Method:      http.MethodGet,
	Path:        "/applications",
	Summary:     "List applications",
	Description: "Lists the applications the user may view.",
	Tags:        []string{tagApplications},
	Security:    restapi.Authenticated,
}, func(ctx context.Context, _ *struct{}) (*struct{ Body []applicationListResponse }, error) {
	perms, err := permissionsFor(restapi.GinContext(ctx))
	if err != nil {
		return nil, err
	}

	applications, err := hubApplications.ListSummaries(ctx, perms)
	if err != nil {
		return nil, internalError()
	}

	response := make([]applicationListResponse, 0, len(applications))
	for i := range applications {
		response = append(response, toApplicationListResponse(&applications[i]))
	}

	return &struct{ Body []applicationListResponse }{Body: response}, nil
})

var GetApplicationHandler = restapi.Handler(huma.Operation{
	OperationID: "get-application",
	Method:      http.MethodGet,
	Path:        "/applications/{id}",
	Summary:     "Get an application",
	Description: requires(models.ResourceApplication, models.ActionRead),
	Tags:        []string{tagApplications},
	Security:    restapi.Authenticated,
	Errors:      []int{http.StatusNotFound, http.StatusForbidden},
}, func(ctx context.Context, input *idInput) (*applicationOutput, error) {
	application, err := gorm.G[models.Application](db.DB).
		Omit("additional_files").
		Preload("Repository", nil).
		Preload("Agent", nil).
		Where("id = ?", input.ID).
		First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("application not found")
		}
		return nil, internalError()
	}

	return &applicationOutput{Body: toApplicationResponse(&application)}, nil
})

var CreateApplicationHandler = restapi.Handler(huma.Operation{
	OperationID:   "create-application",
	Method:        http.MethodPost,
	Path:          "/applications",
	DefaultStatus: http.StatusCreated,
	Summary:       "Create an application",
	Description: "Reads the Compose file and any selected additional files from the latest commit of the branch and starts the first deployment. " +
		"Settings in x-orcacd of the compose file replace those of the request. " +
		"Needs read access to the repository and the agent. Answers 422 when the repository can't be read or x-orcacd is invalid. " +
		requires(models.ResourceApplication, models.ActionCreate),
	Tags:     []string{tagApplications},
	Security: restapi.Authenticated,
	Errors:   []int{http.StatusBadRequest, http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity},
}, func(ctx context.Context, input *struct{ Body createApplicationRequest }) (*applicationOutput, error) {
	c := restapi.GinContext(ctx)
	req := input.Body
	if !validImagePollInterval(req.ImagePollEnabled, req.ImagePollIntervalSeconds) {
		return nil, huma.Error400BadRequest("image poll interval must be between 60 seconds and 30 days")
	}
	if err := checkApplicationSources(c, req.RepositoryId, req.AgentId); err != nil {
		return nil, err
	}

	repoExists, err := hasRecord[models.Repository](c, req.RepositoryId)
	if err != nil {
		return nil, internalError()
	}
	if !repoExists {
		return nil, huma.Error400BadRequest("repository not found")
	}

	agentExists, err := hasRecord[models.Agent](c, req.AgentId)
	if err != nil {
		return nil, internalError()
	}
	if !agentExists {
		return nil, huma.Error400BadRequest("agent not found")
	}

	filePaths := append([]string{}, req.AdditionalFilePaths...)
	slices.Sort(filePaths)
	bundle, latestCommit, err := fetchApplicationBundleAndCommit(ctx, req.RepositoryId, req.Branch, req.Path, filePaths)
	if err != nil {
		return nil, err
	}
	composeSettingsDisabled := req.ComposeSettingsEnabled != nil && !*req.ComposeSettingsEnabled
	cfg, err := parseComposeConfig(&models.Application{ComposeSettingsDisabled: composeSettingsDisabled}, bundle.compose)
	if err != nil {
		return nil, err
	}

	application := models.Application{
		Name:                     crypto.EncryptedString(req.Name),
		NameHash:                 crypto.BlindIndex(models.NormalizeName(req.Name)),
		Icon:                     defaultString(req.Icon, defaultApplicationIcon),
		RepositoryId:             req.RepositoryId,
		AgentId:                  req.AgentId,
		SyncStatus:               models.UnknownSync,
		HealthStatus:             models.UnknownHealth,
		Branch:                   req.Branch,
		Commit:                   latestCommit.Hash,
		CommitMessage:            latestCommit.Message,
		LastSyncedAt:             nil,
		Path:                     req.Path,
		ComposeFile:              crypto.EncryptedString(bundle.compose),
		AdditionalFilePaths:      filePaths,
		AdditionalFiles:          bundle.files,
		Warnings:                 "[]",
		PreviousComposeFile:      crypto.EncryptedString(""),
		ImagePollEnabled:         req.ImagePollEnabled,
		ImagePollIntervalSeconds: req.ImagePollIntervalSeconds,
		DeleteOldImages:          req.DeleteOldImages,
		ComposeSettingsDisabled:  composeSettingsDisabled,
	}
	cfg.Apply(&application)

	if len(filePaths) != 0 {
		application.PendingFilesRevision = uuid.NewString()
	}

	if err := gorm.G[models.Application](db.DB).Select("*").Create(ctx, &application); err != nil {
		if errors.Is(err, gorm.ErrForeignKeyViolated) {
			return nil, huma.Error400BadRequest("invalid repositoryId or agentId")
		}
		if isUniqueConstraintError(err) {
			return nil, huma.Error409Conflict("an application with this name already exists")
		}
		return nil, internalError()
	}

	createdApplication, err := gorm.G[models.Application](db.DB).
		Preload("Repository", nil).
		Preload("Agent", nil).
		Where("id = ?", application.Id).
		First(ctx)
	if err != nil {
		return nil, internalError()
	}

	utils.RecordAuditLog(c, "created", "application", application.Id, createdApplication.Name.String())
	sse.PublishUpdate(sse.TopicApplications.For(createdApplication.Id))

	sendAgentSettings(c, req.AgentId)

	if application_deployer.DefaultApplicationDeployer != nil {
		requestID := uuid.NewString()
		actorUserID, actorName := eventActor(c)
		if _, err := applicationevents.Start(ctx, applicationevents.Params{
			ApplicationID: createdApplication.Id,
			RequestID:     &requestID,
			Type:          models.ApplicationEventDeployment,
			Source:        models.ApplicationEventSourceApplicationCreated,
			ActorUserID:   actorUserID,
			ActorName:     actorName,
		}); err != nil {
			hubApplications.Log.Error().Err(err).Str("applicationId", createdApplication.Id).Msg("failed to record initial deployment event")
		}
		err := application_deployer.TriggerOrDefer(c, application_deployer.DefaultApplicationDeployer, &createdApplication, bundle.compose, requestID)
		if errors.Is(err, application_deployer.ErrDeploymentDeferred) {
			createdApplication.SyncStatus = models.OutOfSync
			createdApplication.CatchUpPending = true
			hubApplications.DefaultCatchUp.ScheduleIfReady(createdApplication.AgentId)
		}
	}

	return &applicationOutput{Body: toApplicationResponse(&createdApplication)}, nil
})

var UpdateApplicationHandler = restapi.Handler(huma.Operation{
	OperationID: "update-application",
	Method:      http.MethodPut,
	Path:        "/applications/{id}",
	Summary:     "Update an application",
	Description: "Reads the Compose file and any selected additional files from the latest commit of the branch again. Moving the application to another agent " +
		"or renaming its compose project removes it from the old agent first, which needs the `application:deploy` permission, " +
		"as does a new source, which also needs read access to the new repository or agent. " +
		"Settings in x-orcacd of the compose file replace those of the request, and the request must not change those that came from it before (409). " +
		"Answers 422 when the repository can't be read or x-orcacd is invalid. " +
		requires(models.ResourceApplication, models.ActionUpdate),
	Tags:     []string{tagApplications},
	Security: restapi.Authenticated,
	Errors:   []int{http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusBadGateway, http.StatusGatewayTimeout},
}, func(ctx context.Context, input *struct {
	ID   string `path:"id" doc:"The ID of the application"`
	Body updateApplicationRequest
}) (*applicationOutput, error) {
	c := restapi.GinContext(ctx)
	id, req := input.ID, input.Body
	if !validImagePollInterval(req.ImagePollEnabled, req.ImagePollIntervalSeconds) {
		return nil, huma.Error400BadRequest("image poll interval must be between 60 seconds and 30 days")
	}

	application, err := gorm.G[models.Application](db.DB).Where("id = ?", id).First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("application not found")
		}
		return nil, internalError()
	}

	requested := application
	if req.Icon != "" {
		requested.Icon = req.Icon
	}
	requested.ImagePollEnabled = req.ImagePollEnabled
	requested.ImagePollIntervalSeconds = req.ImagePollIntervalSeconds
	requested.DeleteOldImages = req.DeleteOldImages
	if req.ComposeSettingsEnabled != nil {
		requested.ComposeSettingsDisabled = !*req.ComposeSettingsEnabled
	}
	// Turning x-orcacd off releases its settings, so they can change with it.
	if composeconfig.Enabled(&requested) {
		if err := checkUnmanaged(&application, &requested); err != nil {
			return nil, err
		}
	}

	// Only a new source needs read access, so the settings of an application
	// can be changed without access to its repository and agent.
	filePaths := application.AdditionalFilePaths
	if req.AdditionalFilePaths != nil {
		filePaths = append([]string{}, (*req.AdditionalFilePaths)...)
		slices.Sort(filePaths)
	}
	filesSelectionChanged := !slices.Equal(filePaths, application.AdditionalFilePaths)
	repositoryId, agentId := req.RepositoryId, req.AgentId
	if repositoryId == application.RepositoryId && req.Branch == application.Branch && req.Path == application.Path && !filesSelectionChanged {
		repositoryId = ""
	}
	if agentId == application.AgentId {
		agentId = ""
	}
	if err := checkApplicationSources(c, repositoryId, agentId); err != nil {
		return nil, err
	}
	// A new source or compose project replaces what is deployed
	if repositoryId != "" || agentId != "" || composeProjectChanged(application.Name.String(), req.Name) {
		perms, err := permissionsFor(c)
		if err != nil {
			return nil, err
		}
		if !perms.Can(models.ResourceApplication, models.ActionDeploy, id) {
			return nil, huma.Error403Forbidden("insufficient permissions to deploy the application")
		}
	}

	repoExists, err := hasRecord[models.Repository](c, req.RepositoryId)
	if err != nil {
		return nil, internalError()
	}
	if !repoExists {
		return nil, huma.Error400BadRequest("repository not found")
	}

	agentExists, err := hasRecord[models.Agent](c, req.AgentId)
	if err != nil {
		return nil, internalError()
	}
	if !agentExists {
		return nil, huma.Error400BadRequest("agent not found")
	}

	bundle, latestCommit, err := fetchApplicationBundleAndCommit(ctx, req.RepositoryId, req.Branch, req.Path, filePaths)
	if err != nil {
		return nil, err
	}
	cfg, err := parseComposeConfig(&requested, bundle.compose)
	if err != nil {
		return nil, err
	}

	nameHash := crypto.BlindIndex(models.NormalizeName(req.Name))
	oldAgentId := application.AgentId
	targetChanged := oldAgentId != req.AgentId || composeProjectChanged(application.Name.String(), req.Name)
	// Moving to another agent or renaming to a different compose project would
	// leave the old containers running, so tear down the old deployment first.
	if targetChanged {
		// Check the name is free on the target agent before tearing down the old
		// deployment, so a conflict doesn't leave the application undeployed.
		conflicts, err := gorm.G[models.Application](db.DB).
			Where("agent_id = ? AND name_hash = ? AND id <> ?", req.AgentId, nameHash, id).
			Count(ctx, "*")
		if err != nil {
			return nil, internalError()
		}
		if conflicts > 0 {
			return nil, huma.Error409Conflict("an application with this name already exists")
		}

		unlockCatchUp := hubApplications.DefaultCatchUp.LockApplication(id)
		defer unlockCatchUp()

		if status, msg := undeployApplication(ctx, &application, "move or rename"); status != 0 {
			return nil, huma.NewError(status, msg)
		}
	}

	application.Name = crypto.EncryptedString(req.Name)
	application.NameHash = nameHash
	application.Icon = requested.Icon
	application.RepositoryId = req.RepositoryId
	application.AgentId = req.AgentId
	application.Branch = req.Branch
	application.Commit = latestCommit.Hash
	application.CommitMessage = latestCommit.Message
	application.Path = req.Path
	if filesSelectionChanged || application.AdditionalFiles != bundle.files ||
		(application.PendingFilesRevision != "" && (repositoryId != "" || agentId != "")) {
		application.PendingFilesRevision = uuid.NewString()
	}
	application.AdditionalFilePaths = append([]string{}, filePaths...)
	application.AdditionalFiles = bundle.files
	if application.ComposeFile.String() != bundle.compose {
		application.Warnings = "[]"
	}
	application.PreviousComposeFile = application.ComposeFile
	application.ComposeFile = crypto.EncryptedString(bundle.compose)
	application.ImagePollEnabled = req.ImagePollEnabled
	application.ImagePollIntervalSeconds = req.ImagePollIntervalSeconds
	application.DeleteOldImages = req.DeleteOldImages
	application.ComposeSettingsDisabled = requested.ComposeSettingsDisabled
	settingColumns := cfg.Apply(&application)

	// The other settings have their own endpoints, so they are only saved
	// when x-orcacd changed them. Moving or renaming clears any stale catch-up
	// intent from the old target.
	omit := []string{"SyncStatus", "HealthStatus", "LastSyncedAt", "LastSyncError", "LastSyncSource", "FailedFilesCommit", "FailedFilesRevision",
		"CurrentDeploymentId", "RolledBackAt", "RolledBackCommit", "RolledBackReason", "AutoSyncPaused",
		"RollbackEnabled", "RollbackOnDeployFailure", "RollbackOnUnhealthy", "RollbackHealthTimeoutSeconds", "RollbackPauseAutoSync",
		"MinimumReleaseAgeSeconds", "ReleaseAgeAllowedRegistries", "ReleaseAgeServiceOverrides", "ReleaseAgeExemptServices",
		"AutoUpdateDisabledServices"}
	if targetChanged {
		application.CatchUpPending = false
	} else {
		omit = append(omit, "CatchUpPending")
	}
	omit = slices.DeleteFunc(omit,
		func(column string) bool { return slices.Contains(settingColumns, column) })
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", id).
		Select("*").
		Omit(omit...).
		Updates(ctx, application); err != nil {
		if errors.Is(err, gorm.ErrForeignKeyViolated) {
			return nil, huma.Error400BadRequest("invalid repositoryId or agentId")
		}
		if isUniqueConstraintError(err) {
			return nil, huma.Error409Conflict("an application with this name already exists")
		}
		return nil, internalError()
	}

	updatedApplication, err := gorm.G[models.Application](db.DB).
		Preload("Repository", nil).
		Preload("Agent", nil).
		Where("id = ?", id).
		First(ctx)
	if err != nil {
		return nil, internalError()
	}

	utils.RecordAuditLog(c, "updated", "application", id, updatedApplication.Name.String())
	sse.PublishUpdate(sse.TopicApplications.For(id))
	sendAgentSettings(c, req.AgentId)
	if oldAgentId != req.AgentId {
		sendAgentSettings(c, oldAgentId)
	}
	if composeconfig.ReleaseAgeChanged(settingColumns) {
		hubApplications.RecheckWaitingImages(ctx, id)
	}

	return &applicationOutput{Body: toApplicationResponse(&updatedApplication)}, nil
})

// parseComposeConfig reads x-orcacd of the compose file of an application,
// answering 422 when it is invalid.
func parseComposeConfig(app *models.Application, composeFile string) (*composeconfig.Config, error) {
	cfg, err := composeconfig.ParseFor(app, composeFile)
	if err != nil {
		return nil, huma.Error422UnprocessableEntity("invalid " + composeconfig.Key + " in the compose file: " + err.Error())
	}
	return cfg, nil
}

// checkUnmanaged answers 409 when a request changes settings that come from
// x-orcacd in the compose file.
func checkUnmanaged(stored, requested *models.Application) error {
	if changes := composeconfig.ManagedChanges(stored, requested); len(changes) > 0 {
		return huma.Error409Conflict(composeconfig.ManagedError(changes))
	}
	return nil
}

// checkApplicationSources checks that the user can read the repository and the
// agent an application is deployed from, since it exposes their files and names.
// An empty ID is not checked.
func checkApplicationSources(c *gin.Context, repositoryId, agentId string) error {
	perms, err := permissionsFor(c)
	if err != nil {
		return err
	}
	if repositoryId != "" && !perms.Can(models.ResourceRepository, models.ActionRead, repositoryId) {
		return huma.Error403Forbidden("insufficient permissions for the repository")
	}
	if agentId != "" && !perms.Can(models.ResourceAgent, models.ActionRead, agentId) {
		return huma.Error403Forbidden("insufficient permissions for the agent")
	}
	return nil
}

// composeProjectChanged reports whether renaming an application changes the
// compose project name the agent deploys it under.
func composeProjectChanged(oldName, newName string) bool {
	oldProject, err := sharedutils.NormalizeProjectName(oldName)
	if err != nil {
		// The agent could never have deployed under the old name.
		return false
	}
	newProject, _ := sharedutils.NormalizeProjectName(newName)
	return oldProject != newProject
}

// undeployApplication removes the application from its agent and waits for
// confirmation. Returns a zero status on success, else the HTTP status and message.
func undeployApplication(ctx context.Context, application *models.Application, action string) (int, string) {
	if websocket.DefaultHub == nil {
		return http.StatusInternalServerError, "hub not initialized"
	}

	ctx, cancel := context.WithTimeout(ctx, agentDeleteTimeout)
	defer cancel()

	result, err := websocket.DefaultHub.RemoveApplication(ctx, application.AgentId, application.Id, application.Name.String())
	if err != nil {
		if errors.Is(err, websocket.ErrAgentOffline) {
			return http.StatusConflict, "agent is offline; cannot " + action + " application while its containers may still be running"
		}
		return http.StatusGatewayTimeout, "agent did not respond to the delete request"
	}
	if !result.Success {
		return http.StatusBadGateway, "agent failed to remove application: " + result.ErrorMessage
	}

	return 0, ""
}

var DeleteApplicationHandler = restapi.Handler(huma.Operation{
	OperationID: "delete-application",
	Method:      http.MethodDelete,
	Path:        "/applications/{id}",
	Summary:     "Delete an application",
	Description: "Removes the application from its agent first and waits for it, so it fails while the agent is offline. " +
		requires(models.ResourceApplication, models.ActionDelete),
	Tags:     []string{tagApplications},
	Security: restapi.Authenticated,
	Errors:   []int{http.StatusNotFound, http.StatusConflict, http.StatusForbidden, http.StatusBadGateway, http.StatusGatewayTimeout},
}, func(ctx context.Context, input *idInput) (*restapi.MessageOutput, error) {
	c := restapi.GinContext(ctx)
	id := input.ID

	application, err := gorm.G[models.Application](db.DB).Where("id = ?", id).First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("application not found")
		}
		return nil, internalError()
	}

	unlockCatchUp := hubApplications.DefaultCatchUp.LockApplication(id)
	defer unlockCatchUp()

	if status, msg := undeployApplication(ctx, &application, "delete"); status != 0 {
		return nil, huma.NewError(status, msg)
	}

	rowsAffected, err := gorm.G[models.Application](db.DB).Where("id = ?", id).Delete(ctx)
	if err != nil {
		return nil, internalError()
	}
	if rowsAffected == 0 {
		return nil, huma.Error404NotFound("application not found")
	}

	utils.RecordAuditLog(c, "deleted", "application", id, application.Name.String())

	sse.PublishUpdate(sse.TopicApplications)
	// After the update, so clients still get it before losing access
	pruneGrants(ctx)
	sendAgentSettings(c, application.AgentId)

	return restapi.Message("application deleted"), nil
})

var DeployApplicationHandler = restapi.Handler(huma.Operation{
	OperationID:   "deploy-application",
	Method:        http.MethodPost,
	Path:          "/applications/{id}/deploy",
	DefaultStatus: http.StatusAccepted,
	Summary:       "Deploy an application",
	Description: "Deploys the current Compose file and any selected additional files again. The deployment runs in the background, its progress shows in the events of the application. " +
		requires(models.ResourceApplication, models.ActionDeploy),
	Tags:     []string{tagApplications},
	Security: restapi.Authenticated,
	Errors:   []int{http.StatusNotFound, http.StatusConflict, http.StatusForbidden},
}, func(ctx context.Context, input *idInput) (*restapi.MessageOutput, error) {
	if application_deployer.DefaultApplicationDeployer == nil {
		return nil, huma.Error500InternalServerError("application deployer not initialized")
	}

	c := restapi.GinContext(ctx)
	id := input.ID
	application, err := gorm.G[models.Application](db.DB).
		Preload("Repository", nil).
		Preload("Agent", nil).
		Where("id = ?", id).
		First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("application not found")
		}
		return nil, internalError()
	}

	actorUserID, actorName := eventActor(c)
	err = hubApplications.Deploy(ctx, &application, hubApplications.SyncOrigin{
		Source:      models.ApplicationEventSourceManual,
		ActorUserID: actorUserID,
		ActorName:   actorName,
	})
	if err != nil {
		if errors.Is(err, application_deployer.ErrAgentOffline) {
			return nil, huma.Error409Conflict("agent is offline; cannot deploy application")
		}
		if errors.Is(err, application_deployer.ErrAgentFileSyncUnsupported) {
			return nil, huma.Error409Conflict(err.Error())
		}
		return nil, huma.Error500InternalServerError(fmt.Sprintf("failed to trigger application deploy: %v", err))
	}

	return restapi.Message("deployment started"), nil
})

// PullApplicationImagesHandler asks the agent to pull newer images for the
// application and redeploy it when any image changed.
var PullApplicationImagesHandler = restapi.Handler(huma.Operation{
	OperationID:   "pull-application-images",
	Method:        http.MethodPost,
	Path:          "/applications/{id}/pull-images",
	DefaultStatus: http.StatusAccepted,
	Summary:       "Pull the images of an application",
	Description: "Asks the agent to pull newer images and redeploy the services whose images changed. " +
		"Services without automatic image updates are left as they are. " +
		"Not possible while the application is rolled back, or when its agent must be upgraded to leave services without automatic image updates as they are (409). " +
		requires(models.ResourceApplication, models.ActionPullImages),
	Tags:     []string{tagApplications},
	Security: restapi.Authenticated,
	Errors:   []int{http.StatusNotFound, http.StatusConflict, http.StatusForbidden},
}, func(ctx context.Context, input *idInput) (*restapi.MessageOutput, error) {
	application, err := gorm.G[models.Application](db.DB).Where("id = ?", input.ID).First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("application not found")
		}
		return nil, internalError()
	}

	if application.RolledBackAt != nil {
		return nil, huma.Error409Conflict("application is rolled back; deploy it again before pulling images")
	}

	if err := hubApplications.CheckImagePull(&application, nil); err != nil {
		return nil, huma.Error409Conflict(err.Error())
	}

	actorUserID, actorName := eventActor(restapi.GinContext(ctx))
	accepted := hubApplications.TriggerImagePull(&application, hubApplications.SyncOrigin{
		Source:      models.ApplicationEventSourceManual,
		ActorUserID: actorUserID,
		ActorName:   actorName,
	})
	if !accepted {
		return nil, huma.Error409Conflict("agent is offline; cannot pull images")
	}

	return restapi.Message("image pull started"), nil
})

func toApplicationListResponse(app *models.Application) applicationListResponse {
	return applicationListResponse{
		Id:               app.Id,
		Icon:             app.Icon,
		Name:             app.Name.String(),
		HealthStatus:     string(app.HealthStatus),
		SyncStatus:       string(app.SyncStatus),
		CatchUpPending:   app.CatchUpPending,
		Branch:           app.Branch,
		Commit:           app.Commit,
		LastSyncedAt:     formatTimestamp(app.LastSyncedAt),
		LastSyncError:    normalizeSyncError(app.LastSyncError),
		Path:             app.Path,
		RepositoryId:     app.RepositoryId,
		RepositoryName:   app.Repository.Name,
		AgentId:          app.AgentId,
		AgentName:        app.Agent.Name.String(),
		AgentStatus:      toAgentStatus(app.Agent.Status),
		RolledBackAt:     formatTimestamp(app.RolledBackAt),
		RolledBackCommit: app.RolledBackCommit,
	}
}

// normalizeSyncError returns nil for a missing or empty error so the JSON field is
// omitted (cleared errors are stored as "").
func normalizeSyncError(e *string) *string {
	if e == nil || *e == "" {
		return nil
	}
	return e
}

// normalizeSyncSource returns nil for a missing or empty source so the JSON field
// is omitted (syncs with an unknown trigger store "").
func normalizeSyncSource(source *models.ApplicationEventSource) *string {
	if source == nil || *source == "" {
		return nil
	}
	s := string(*source)
	return &s
}

func toApplicationResponse(app *models.Application) applicationResponse {
	warnings, err := composewarnings.Decode(app.Warnings)
	if err != nil {
		hubApplications.Log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to decode application warnings")
	}

	resp := applicationResponse{
		Id:                       app.Id,
		Icon:                     app.Icon,
		Name:                     app.Name.String(),
		RepositoryId:             app.RepositoryId,
		RepositoryName:           app.Repository.Name,
		RepositoryUrl:            app.Repository.Url,
		RepositorySyncType:       string(app.Repository.SyncType),
		AgentId:                  app.AgentId,
		AgentName:                app.Agent.Name.String(),
		AgentStatus:              toAgentStatus(app.Agent.Status),
		SyncStatus:               string(app.SyncStatus),
		CatchUpPending:           app.CatchUpPending,
		HealthStatus:             string(app.HealthStatus),
		Branch:                   app.Branch,
		Commit:                   app.Commit,
		CommitMessage:            app.CommitMessage,
		LastSyncedAt:             formatTimestamp(app.LastSyncedAt),
		LastSyncError:            normalizeSyncError(app.LastSyncError),
		LastSyncSource:           normalizeSyncSource(app.LastSyncSource),
		Path:                     app.Path,
		CreatedAt:                app.CreatedAt.Format(time.RFC3339),
		UpdatedAt:                app.UpdatedAt.Format(time.RFC3339),
		AdditionalFilePaths:      append([]string{}, app.AdditionalFilePaths...),
		ComposeFile:              app.ComposeFile.String(),
		PreviousComposeFile:      app.PreviousComposeFile.String(),
		ImagePollEnabled:         app.ImagePollEnabled,
		ImagePollIntervalSeconds: app.ImagePollIntervalSeconds,
		DeleteOldImages:          app.DeleteOldImages,
		CurrentDeploymentId:      app.CurrentDeploymentId,
		RolledBackAt:             formatTimestamp(app.RolledBackAt),
		RolledBackCommit:         app.RolledBackCommit,
		RolledBackReason:         app.RolledBackReason,
		AutoSyncPaused:           app.AutoSyncPaused,
		Rollback: rollbackSettingsResponse{
			Enabled:              app.RollbackEnabled,
			OnDeployFailure:      app.RollbackOnDeployFailure,
			OnUnhealthy:          app.RollbackOnUnhealthy,
			HealthTimeoutSeconds: app.RollbackHealthTimeoutSeconds,
			PauseAutoSync:        app.RollbackPauseAutoSync,
		},
		ReleaseAge:          toReleaseAgeSettings(app),
		AutoUpdate:          autoUpdateSettings{DisabledServices: nonNil(app.AutoUpdateDisabledServices)},
		ImageWebhookEnabled: app.ImageWebhookSecret != nil,
		Warnings:            warnings,
		ManagedSettings:     nonNil(app.ManagedSettings),

		ComposeSettingsEnabled:       !app.ComposeSettingsDisabled,
		ComposeSettingsDisabledByHub: composeconfig.Disabled,
	}
	if app.ImageWebhookSecret != nil {
		webhookUrl := fmt.Sprintf("%s/api/v1/webhooks/images/%s", appUrl, app.Id)
		resp.ImageWebhookUrl = &webhookUrl
	}
	return resp
}

func sendAgentSettings(c *gin.Context, agentID string) {
	websocket.SendAgentSettings(c.Request.Context(), agentID, &hubApplications.Log)
}

type applicationBundle struct {
	compose string
	files   crypto.EncryptedBlob
}

func fetchApplicationBundleAndCommit(ctx context.Context, repositoryID, branch, path string, filePaths []string) (applicationBundle, repositories.CommitInfo, error) {
	if _, err := hubApplications.AdditionalFileDestinations(path, filePaths); err != nil {
		return applicationBundle{}, repositories.CommitInfo{}, huma.Error400BadRequest(err.Error())
	}

	repo, err := gorm.G[models.Repository](db.DB).Where("id = ?", repositoryID).First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return applicationBundle{}, repositories.CommitInfo{}, huma.Error400BadRequest("repository not found")
		}
		return applicationBundle{}, repositories.CommitInfo{}, internalError()
	}

	provider, err := repositories.Get(repo.Provider)
	if err != nil {
		return applicationBundle{}, repositories.CommitInfo{}, huma.Error400BadRequest("unsupported provider")
	}

	latestCommit, err := provider.GetLatestCommit(ctx, &repo, branch)
	if err != nil {
		return applicationBundle{}, repositories.CommitInfo{}, huma.Error422UnprocessableEntity(err.Error())
	}

	if err := repositories.VerifyCommit(ctx, provider, &repo, latestCommit.Hash); err != nil {
		return applicationBundle{}, repositories.CommitInfo{}, huma.Error422UnprocessableEntity(err.Error())
	}

	composeFile, err := provider.GetFileContent(ctx, &repo, latestCommit.Hash, path)
	if err != nil {
		return applicationBundle{}, repositories.CommitInfo{}, huma.Error422UnprocessableEntity(err.Error())
	}

	files, err := hubApplications.FetchAdditionalFiles(ctx, provider, &repo, latestCommit.Hash, path, filePaths)
	if err != nil {
		return applicationBundle{}, repositories.CommitInfo{}, huma.Error422UnprocessableEntity(err.Error())
	}
	return applicationBundle{compose: composeFile, files: files}, latestCommit, nil
}

func parseRFC3339Timestamp(value *string) (*time.Time, bool) {
	if value == nil || *value == "" {
		return nil, true
	}

	parsed, err := time.Parse(time.RFC3339, *value)
	if err != nil {
		return nil, false
	}

	return &parsed, true
}

func formatTimestamp(value *time.Time) *string {
	if value == nil {
		return nil
	}

	formatted := value.Format(time.RFC3339)
	return &formatted
}

func hasRecord[T any](c *gin.Context, id string) (bool, error) {
	count, err := gorm.G[T](db.DB).Where("id = ?", id).Count(c.Request.Context(), "*")
	if err != nil {
		return false, err
	}
	return count > 0, nil
}
