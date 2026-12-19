package docker

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	composetypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/distribution/reference"
	godigest "github.com/opencontainers/go-digest"
)

// ReleaseAgePolicy holds back updated images until they were pushed to their
// registry at least MinimumAge ago. This gives maintainers and scanners time to
// remove a malicious version before it is deployed.
type ReleaseAgePolicy struct {
	MinimumAge time.Duration
	// ServiceMinimumAge overrides MinimumAge per compose service.
	ServiceMinimumAge map[string]time.Duration
	// AllowedRegistries skip the check.
	AllowedRegistries []string
	// EnforcedMinimumAge is the least age of every image, which neither labels,
	// service overrides nor AllowedRegistries lower. Images of
	// EnforcedExemptRegistries and EnforcedExemptServices skip it.
	EnforcedMinimumAge       time.Duration
	EnforcedExemptRegistries []string
	EnforcedExemptServices   []string
	// WebhookImages limit the pull to these images, e.g. the ones an image pull
	// webhook announced. They wait for the release age like any other image.
	WebhookImages []string
	// AutoUpdateDisabledServices are checked, but only updated when Services
	// names them.
	AutoUpdateDisabledServices []string
	// Services limit the pull to these services, which are updated even when
	// their automatic updates are off.
	Services []string
	// waitingServices are services without automatic updates that a pull
	// named, but that wait for their release age. Later pulls finish them.
	waitingServices []string
}

func ReleaseAgePolicyFromProto(policy *messages.ReleaseAgePolicy, webhookImages, pullServices []string) ReleaseAgePolicy {
	var services map[string]time.Duration
	for service, seconds := range policy.GetServiceMinimumSeconds() {
		if services == nil {
			services = make(map[string]time.Duration)
		}
		services[service] = time.Duration(seconds) * time.Second
	}
	return ReleaseAgePolicy{
		MinimumAge:                 time.Duration(policy.GetMinimumSeconds()) * time.Second,
		ServiceMinimumAge:          services,
		AllowedRegistries:          policy.GetAllowedRegistries(),
		EnforcedMinimumAge:         time.Duration(policy.GetEnforcedMinimumSeconds()) * time.Second,
		EnforcedExemptRegistries:   policy.GetEnforcedExemptRegistries(),
		EnforcedExemptServices:     policy.GetEnforcedExemptServices(),
		WebhookImages:              webhookImages,
		AutoUpdateDisabledServices: policy.GetAutoUpdateDisabledServices(),
		Services:                   pullServices,
	}
}

func (p ReleaseAgePolicy) equal(other ReleaseAgePolicy) bool {
	return p.MinimumAge == other.MinimumAge &&
		maps.Equal(p.ServiceMinimumAge, other.ServiceMinimumAge) &&
		slices.Equal(p.AllowedRegistries, other.AllowedRegistries) &&
		p.EnforcedMinimumAge == other.EnforcedMinimumAge &&
		slices.Equal(p.EnforcedExemptRegistries, other.EnforcedExemptRegistries) &&
		slices.Equal(p.EnforcedExemptServices, other.EnforcedExemptServices) &&
		slices.Equal(p.WebhookImages, other.WebhookImages) &&
		slices.Equal(p.AutoUpdateDisabledServices, other.AutoUpdateDisabledServices) &&
		slices.Equal(p.Services, other.Services)
}

// skipReason returns why a pull leaves the image of a use as it is, or an
// empty reason if the pull may update it. A use that isn't part of the pull
// is skipped and keeps its last reported state, while the new image of a
// service without automatic updates is reported as available.
func (p ReleaseAgePolicy) skipReason(service composetypes.ServiceConfig) (messages.ImageUpdateStatus, string) {
	if len(p.Services) > 0 && !slices.Contains(p.Services, service.Name) {
		return messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_SKIPPED, "not part of this pull"
	}
	if len(p.WebhookImages) > 0 &&
		!slices.ContainsFunc(p.WebhookImages, func(image string) bool { return sameTag(image, service.Image) }) {
		return messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_SKIPPED, "not part of this pull, image polling updates it"
	}
	if len(p.Services) == 0 && slices.Contains(p.AutoUpdateDisabledServices, service.Name) &&
		!slices.Contains(p.waitingServices, service.Name) {
		return messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_AVAILABLE, "automatic image updates are turned off for this service"
	}
	return messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_UNSPECIFIED, ""
}

func (p ReleaseAgePolicy) minimumAge(service composetypes.ServiceConfig) time.Duration {
	if age, ok := p.ServiceMinimumAge[service.Name]; ok {
		return age
	}
	return p.MinimumAge
}

func (p ReleaseAgePolicy) enforcedMinimumAge(service composetypes.ServiceConfig) time.Duration {
	if slices.Contains(p.EnforcedExemptServices, service.Name) ||
		slices.Contains(p.EnforcedExemptRegistries, registryHost(service.Image)) {
		return 0
	}
	return p.EnforcedMinimumAge
}

// setMinimumAge records the minimum release age of the service in update and
// returns it. The enforced minimum raises a lower one.
func (p ReleaseAgePolicy) setMinimumAge(service composetypes.ServiceConfig, update *messages.ImageUpdate) time.Duration {
	age := p.minimumAge(service)
	if enforced := p.enforcedMinimumAge(service); enforced > age {
		age = enforced
		update.MinimumAgeEnforced = true
	}
	update.MinimumAgeSeconds = int64(age / time.Second)
	return age
}

// exempt reports whether imageRef only waits for the enforced minimum, as it
// is from an allowed registry.
func (p ReleaseAgePolicy) exempt(imageRef string) bool {
	return slices.Contains(p.AllowedRegistries, registryHost(imageRef))
}

// setExemptMinimumAge records the minimum release age of the exempt image of
// the service in update and returns it.
func (p ReleaseAgePolicy) setExemptMinimumAge(service composetypes.ServiceConfig, update *messages.ImageUpdate) time.Duration {
	age := p.enforcedMinimumAge(service)
	update.MinimumAgeSeconds = int64(age / time.Second)
	update.MinimumAgeEnforced = age > 0
	return age
}

// reportMinimumAge records in update the minimum release age an update of the
// image of the service would wait for.
func (p ReleaseAgePolicy) reportMinimumAge(service composetypes.ServiceConfig, update *messages.ImageUpdate) {
	if p.setMinimumAge(service, update); p.exempt(service.Image) {
		p.setExemptMinimumAge(service, update)
	}
}

// evaluateUpdate decides whether the service's image may be updated to digest
// and records why in update. It returns whether the age of the digest was
// checked, which means it has to be pulled by that digest.
func (c *Client) evaluateUpdate(ctx context.Context, appID string, policy ReleaseAgePolicy, service composetypes.ServiceConfig, digest string, update *messages.ImageUpdate) (checked bool) {
	update.Status = messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_UPDATED

	minimumAge := policy.setMinimumAge(service, update)
	if minimumAge <= 0 {
		return false
	}
	if policy.exempt(service.Image) {
		if minimumAge = policy.setExemptMinimumAge(service, update); minimumAge <= 0 {
			return false
		}
	}

	since := "pushed"
	pushed, err := getPushTime(ctx, c.cli, service.Image, digest)
	if err != nil {
		// The age counts from when the agent first saw the digest instead. That
		// is never before the push and can't be backdated by the publisher.
		c.log.Debug().Err(err).Str("image", service.Image).Msg("no push time, using the first time the digest was seen")
		pushed = c.firstSeenAt(appID, tagKey(service.Image), digest)
		update.FirstSeen = true
		since = "first seen"
	}
	eligible := pushed.Add(minimumAge)
	update.PushedAt = pushed.Unix()
	update.EligibleAt = eligible.Unix()
	if time.Now().Before(eligible) {
		update.Status = messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_WAITING
		update.Reason = fmt.Sprintf("%s at %s, waiting until %s (minimum release age %s)",
			since, pushed.UTC().Format(time.RFC3339), eligible.UTC().Format(time.RFC3339), formatReleaseAge(minimumAge))
		return false
	}
	return true
}

type firstSeenDigest struct {
	digest string
	at     time.Time
}

// firstSeenAt returns when the agent first saw digest as the new image of the
// image tag of the application. It is kept in memory, so it starts over when the agent restarts,
// which only makes the update wait longer.
func (c *Client) firstSeenAt(appID, image, digest string) time.Time {
	c.releaseAgeMu.Lock()
	defer c.releaseAgeMu.Unlock()

	key := appID + "/" + image
	if seen, ok := c.firstSeen[key]; ok && seen.digest == digest {
		return seen.at
	}
	if c.firstSeen == nil {
		c.firstSeen = make(map[string]firstSeenDigest)
	}
	now := time.Now()
	c.firstSeen[key] = firstSeenDigest{digest: digest, at: now}
	return now
}

// namedWaits returns the services without automatic updates of the
// application that a pull named and that wait for their release age.
func (c *Client) namedWaits(appID string) []string {
	c.releaseAgeMu.Lock()
	defer c.releaseAgeMu.Unlock()
	return slices.Clone(c.waiting[appID])
}

// rememberNamedWaits keeps the services without automatic updates that a pull
// named, or that waited before, while they wait for their release age, so a
// later pull updates them once they are old enough. Like the first seen times
// they are kept in memory only.
func (c *Client) rememberNamedWaits(appID string, policy ReleaseAgePolicy, updates []*messages.ImageUpdate) {
	waiting := slices.Clone(policy.waitingServices)
	for _, update := range updates {
		service := update.Service
		named := slices.Contains(policy.Services, service) || slices.Contains(policy.waitingServices, service)
		if !named || !slices.Contains(policy.AutoUpdateDisabledServices, service) {
			waiting = slices.DeleteFunc(waiting, func(name string) bool { return name == service })
			continue
		}
		switch update.Status {
		case messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_WAITING, messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_BLOCKED:
			if !slices.Contains(waiting, service) {
				waiting = append(waiting, service)
			}
		case messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_UPDATED, messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_UP_TO_DATE:
			waiting = slices.DeleteFunc(waiting, func(name string) bool { return name == service })
		}
	}

	c.releaseAgeMu.Lock()
	defer c.releaseAgeMu.Unlock()
	if len(waiting) == 0 {
		delete(c.waiting, appID)
		return
	}
	if c.waiting == nil {
		c.waiting = make(map[string][]string)
	}
	c.waiting[appID] = waiting
}

// isHeldBack reports whether an update waits for the release age policy.
func isHeldBack(update *messages.ImageUpdate) bool {
	return update.Status == messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_WAITING ||
		update.Status == messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_BLOCKED ||
		update.Status == messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_SKIPPED
}

// sameTag reports whether two image references name the same repository and
// tag, a missing tag being "latest". A reference without a tag, e.g. one pinned
// to a digest, only matches itself.
func sameTag(a, b string) bool {
	namedA, errA := reference.ParseNormalizedNamed(a)
	namedB, errB := reference.ParseNormalizedNamed(b)
	if errA != nil || errB != nil {
		return false
	}
	return reference.TagNameOnly(namedA).String() == reference.TagNameOnly(namedB).String()
}

// tagKey returns the normalized repository and tag of imageRef, e.g.
// "docker.io/library/redis:latest" for "redis".
func tagKey(imageRef string) string {
	named, err := reference.ParseNormalizedNamed(imageRef)
	if err != nil {
		return imageRef
	}
	return reference.TagNameOnly(named).String()
}

// pinnedRef returns imageRef pinned to digest, e.g. "redis@sha256:…".
func pinnedRef(imageRef, digest string) (string, error) {
	named, err := reference.ParseNormalizedNamed(imageRef)
	if err != nil {
		return "", err
	}
	pinned, err := reference.WithDigest(reference.TrimNamed(named), godigest.Digest(digest))
	if err != nil {
		return "", err
	}
	return pinned.String(), nil
}

func formatReleaseAge(age time.Duration) string {
	day := 24 * time.Hour
	if age%day == 0 {
		return fmt.Sprintf("%dd", age/day)
	}
	return age.String()
}
