package composeconfig

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/releaseage"
	"go.yaml.in/yaml/v3"
)

// serviceReleaseAgePrefix names the release age of a service in
// ManagedSettings, followed by the service name.
const serviceReleaseAgePrefix = releaseage.ServiceSettingPrefix

// serviceAutoUpdatePrefix names whether a service is updated automatically
// in ManagedSettings, followed by the service name.
const serviceAutoUpdatePrefix = "autoUpdate.services."

// maxServiceReleaseAges matches the API's limit of service overrides, and
// maxDisabledAutoUpdates its limit of services without automatic updates.
const (
	maxServiceReleaseAges  = 100
	maxDisabledAutoUpdates = 100
)

// ServiceReleaseAgeSetting is the setting of the minimum release age of a
// compose service.
func ServiceReleaseAgeSetting(service string) string {
	return serviceReleaseAgePrefix + service
}

func ServiceAutoUpdateSetting(service string) string {
	return serviceAutoUpdatePrefix + service
}

// parseServices reads x-orcacd of every compose service. Services that aren't
// mappings are left to compose, which reports them.
func parseServices(cfg *Config, raw any) error {
	services, ok := asMap(raw)
	if !ok {
		return nil
	}
	var errs []error
	for _, name := range sortedKeys(services) {
		service, ok := asMap(services[name])
		if !ok || service[Key] == nil {
			continue
		}
		path := "services." + quoteKey(name) + "." + Key
		block, ok := asMap(service[Key])
		if !ok {
			errs = append(errs, fmt.Errorf("%s: must be a mapping", path))
			continue
		}
		for _, key := range sortedKeys(block) {
			switch key {
			case "release-age":
				seconds, err := durationBetween(0, models.MaxMinimumReleaseAgeSeconds)(block[key])
				if err != nil {
					errs = append(errs, fmt.Errorf("%s.%s: %w", path, key, err))
					continue
				}
				cfg.serviceReleaseAges[name] = seconds
			case "auto-update":
				enabled, err := parseBool(block[key])
				if err != nil {
					errs = append(errs, fmt.Errorf("%s.%s: %w", path, key, err))
					continue
				}
				cfg.serviceAutoUpdates[name] = enabled
			default:
				errs = append(errs, fmt.Errorf("%s: unknown key %s", path, quoteKey(key)))
			}
		}
	}
	if len(cfg.serviceReleaseAges) > maxServiceReleaseAges {
		errs = append(errs, fmt.Errorf("at most %d services can set a release-age", maxServiceReleaseAges))
	}
	if len(cfg.disabledAutoUpdates()) > maxDisabledAutoUpdates {
		errs = append(errs, fmt.Errorf("at most %d services can set auto-update to false", maxDisabledAutoUpdates))
	}
	return errors.Join(errs...)
}

// disabledAutoUpdates returns the services whose x-orcacd turns automatic
// image updates off, sorted by name.
func (c *Config) disabledAutoUpdates() []string {
	var services []string
	for _, service := range sortedKeys(c.serviceAutoUpdates) {
		if !c.serviceAutoUpdates[service] {
			services = append(services, service)
		}
	}
	return services
}

// ServiceNames returns the names of the services of a compose file, sorted.
// It reports false for a file that isn't valid YAML.
func ServiceNames(compose string) ([]string, bool) {
	var document map[string]any
	if len(compose) > maxComposeSize || yaml.Unmarshal([]byte(compose), &document) != nil {
		return nil, false
	}
	services, _ := asMap(document["services"])
	return sortedKeys(services), true
}

// asMap returns a YAML mapping with string keys. Mappings with keys that
// aren't strings, like a service named 2048, decode with keys of any type.
func asMap(value any) (map[string]any, bool) {
	switch m := value.(type) {
	case map[string]any:
		return m, true
	case map[any]any:
		converted := make(map[string]any, len(m))
		for key, item := range m {
			converted[fmt.Sprint(key)] = item
		}
		return converted, true
	}
	return nil, false
}

// applyServices sets the release ages of the services in x-orcacd. Overrides
// that x-orcacd set before but no longer does are removed, those set through
// the API stay. A service whose age x-orcacd sets loses the exemption from the
// global minimum an admin gave it, as that was for the age the admin set.
func (c *Config) applyServices(app *models.Application) []string {
	overrides := maps.Clone(app.ReleaseAgeServiceOverrides)
	if overrides == nil {
		overrides = map[string]int64{}
	}
	for _, setting := range app.ManagedSettings {
		service, ok := strings.CutPrefix(setting, serviceReleaseAgePrefix)
		if _, set := c.serviceReleaseAges[service]; ok && !set {
			delete(overrides, service)
		}
	}
	maps.Copy(overrides, c.serviceReleaseAges)

	var changed []string
	if !maps.Equal(app.ReleaseAgeServiceOverrides, overrides) {
		app.ReleaseAgeServiceOverrides = overrides
		changed = append(changed, "ReleaseAgeServiceOverrides")
	}
	exempt := slices.DeleteFunc(slices.Clone(app.ReleaseAgeExemptServices), func(service string) bool {
		_, set := c.serviceReleaseAges[service]
		return set
	})
	if len(exempt) != len(app.ReleaseAgeExemptServices) {
		app.ReleaseAgeExemptServices = exempt
		changed = append(changed, "ReleaseAgeExemptServices")
	}
	if disabled := c.applyAutoUpdates(app); !slices.Equal(disabled, app.AutoUpdateDisabledServices) {
		app.AutoUpdateDisabledServices = disabled
		changed = append(changed, "AutoUpdateDisabledServices")
	}
	return changed
}

// applyAutoUpdates returns the services without automatic image updates once
// x-orcacd applied. A service x-orcacd no longer sets auto-update for is
// updated automatically again, one turned off through the API stays off.
func (c *Config) applyAutoUpdates(app *models.Application) []string {
	disabled := slices.DeleteFunc(slices.Clone(app.AutoUpdateDisabledServices), func(service string) bool {
		if _, set := c.serviceAutoUpdates[service]; set {
			return true
		}
		return slices.Contains(app.ManagedSettings, ServiceAutoUpdateSetting(service))
	})
	disabled = append(disabled, c.disabledAutoUpdates()...)
	if disabled == nil {
		return []string{}
	}
	slices.Sort(disabled)
	return disabled
}
