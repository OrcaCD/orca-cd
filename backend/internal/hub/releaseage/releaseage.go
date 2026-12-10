// Package releaseage resolves the minimum release age of an application from
// its own settings and the global defaults.
package releaseage

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"gorm.io/gorm"
)

// ServiceSettingPrefix names the release age of a service in the managed
// settings of an application, followed by the service name.
const ServiceSettingPrefix = "releaseAge.serviceOverrides."

const (
	maxAllowedRegistries = 50
	maxRegistryLength    = 253
)

// NormalizeRegistries lowercases and deduplicates registry hosts like
// "registry.example.com:5000". It reports false for an invalid host or more
// than 50 hosts.
func NormalizeRegistries(registries []string) ([]string, bool) {
	if len(registries) > maxAllowedRegistries {
		return nil, false
	}
	normalized := make([]string, 0, len(registries))
	for _, registry := range registries {
		registry = strings.ToLower(strings.TrimSpace(registry))
		if registry == "" || len(registry) > maxRegistryLength || strings.ContainsAny(registry, "/ \t@") {
			return nil, false
		}
		if !slices.Contains(normalized, registry) {
			normalized = append(normalized, registry)
		}
	}
	return normalized, true
}

// Global returns the global settings. Without a database or a row, e.g. in
// tests that don't run the migrations, the release age is disabled.
func Global(ctx context.Context) (models.Settings, error) {
	if db.DB == nil {
		return models.Settings{Id: models.SettingsId}, nil
	}
	settings, err := gorm.G[models.Settings](db.DB).Where("id = ?", models.SettingsId).First(ctx)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.Settings{Id: models.SettingsId}, nil
	}
	return settings, err
}

// MinimumSeconds returns the minimum release age of the application, and
// whether it uses the global one. The global minimum is also the least one, as
// it may have been raised after the application set its own.
func MinimumSeconds(app *models.Application, global models.Settings) (seconds int64, inherited bool) {
	if app.MinimumReleaseAgeSeconds == nil || *app.MinimumReleaseAgeSeconds < global.MinimumReleaseAgeSeconds {
		return global.MinimumReleaseAgeSeconds, true
	}
	return *app.MinimumReleaseAgeSeconds, false
}

// AllowedRegistries returns the global registries and those of the application.
func AllowedRegistries(app *models.Application, global models.Settings) []string {
	registries := slices.Clone(global.ReleaseAgeAllowedRegistries)
	for _, registry := range app.ReleaseAgeAllowedRegistries {
		if !slices.Contains(registries, registry) {
			registries = append(registries, registry)
		}
	}
	return registries
}

// ExemptServices returns the services whose override the global minimum
// doesn't raise. Once x-orcacd sets the age of a service, it no longer is the
// one an admin allowed.
func ExemptServices(app *models.Application) []string {
	var services []string
	for _, service := range app.ReleaseAgeExemptServices {
		_, overridden := app.ReleaseAgeServiceOverrides[service]
		if overridden && !slices.Contains(app.ManagedSettings, ServiceSettingPrefix+service) {
			services = append(services, service)
		}
	}
	return services
}

// Policy returns the release age policy of the application for its agent. The
// agent raises service overrides and labels below the global minimum to it,
// except for the exempt services.
func Policy(app *models.Application, global models.Settings) *messages.ReleaseAgePolicy {
	seconds, _ := MinimumSeconds(app, global)
	return &messages.ReleaseAgePolicy{
		MinimumSeconds:           seconds,
		AllowedRegistries:        AllowedRegistries(app, global),
		ServiceMinimumSeconds:    app.ReleaseAgeServiceOverrides,
		EnforcedMinimumSeconds:   global.MinimumReleaseAgeSeconds,
		EnforcedExemptRegistries: global.ReleaseAgeAllowedRegistries,
		EnforcedExemptServices:   ExemptServices(app),
	}
}
