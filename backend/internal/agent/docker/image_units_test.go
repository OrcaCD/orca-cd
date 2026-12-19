package docker

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	composetypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/cli/cli/command"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/client"
)

// stubPushTimes stubs the push time of every image by its reference.
func stubPushTimes(t *testing.T, pushed map[string]time.Time) {
	t.Helper()
	orig := getPushTime
	t.Cleanup(func() { getPushTime = orig })
	getPushTime = func(_ context.Context, _ command.Cli, ref, _ string) (time.Time, error) {
		at, ok := pushed[ref]
		if !ok {
			t.Errorf("unexpected push time lookup of %s", ref)
		}
		return at, nil
	}
}

// stubUnitProject loads services as the project and records what is pulled,
// deployed and tagged.
func stubUnitProject(t *testing.T, services composetypes.Services) (pulled, upped **composetypes.Project, tagged *[]string) {
	t.Helper()
	loadProject = func(context.Context, api.Compose, api.ProjectLoadOptions) (*composetypes.Project, error) {
		project := &composetypes.Project{Name: "myapp", Services: composetypes.Services{}}
		for name, service := range services {
			service.Name = name
			project.Services[name] = service
		}
		return project, nil
	}
	pulled, upped, tagged = new(*composetypes.Project), new(*composetypes.Project), new([]string)
	pullProject = func(_ context.Context, _ api.Compose, project *composetypes.Project, _ api.PullOptions) error {
		*pulled = project
		return nil
	}
	upProject = func(_ context.Context, _ api.Compose, project *composetypes.Project, _ api.UpOptions) error {
		*upped = project
		return nil
	}
	tagImage = func(_ context.Context, _ client.APIClient, source, target string) error {
		*tagged = append(*tagged, source+" -> "+target)
		return nil
	}
	return pulled, upped, tagged
}

func serviceWith(image string, hookImages ...string) composetypes.ServiceConfig {
	service := composetypes.ServiceConfig{Image: image}
	for _, hookImage := range hookImages {
		service.PreStart = append(service.PreStart, composetypes.PreStartHook{Image: hookImage})
	}
	return service
}

// Pulling a tag changes the image of every service that uses it, so they all
// wait for the strictest release age among them.
func TestCheckAndPullImages_SharedTagWaitsForTheStrictestAge(t *testing.T) {
	c := setupStaleImage(t)
	stubPushTime(t, time.Now().Add(-48*time.Hour), nil)
	pulled, _, _ := stubUnitProject(t, composetypes.Services{
		"web":    serviceWith("ghcr.io/org/app:1.0"),
		"worker": serviceWith("ghcr.io/org/app:1.0"),
		"api":    serviceWith("ghcr.io/org/app:1.0"),
	})

	policy := ReleaseAgePolicy{MinimumAge: 24 * time.Hour, ServiceMinimumAge: map[string]time.Duration{"web": 0, "worker": 7 * 24 * time.Hour}}
	updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, policy)
	if err != nil || updated || *pulled != nil {
		t.Fatalf("expected the update to wait, got updated=%v err=%v pulled=%v", updated, err, *pulled != nil)
	}
	if len(images) != 3 {
		t.Fatalf("expected 3 image updates, got %v", images)
	}
	var workerEligible int64
	for _, update := range images {
		if update.Service == "worker" {
			workerEligible = update.EligibleAt
		}
	}
	for _, update := range images {
		if update.Status != messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_WAITING || update.EligibleAt != workerEligible {
			t.Errorf("%s: status %v eligible at %d, want waiting until %d", update.Service, update.Status, update.EligibleAt, workerEligible)
		}
		if update.Service != "worker" && !strings.Contains(update.Reason, "service worker uses the same image tag") {
			t.Errorf("%s: unexpected reason %q", update.Service, update.Reason)
		}
	}
	if got := images[0]; got.Service != "api" || got.MinimumAgeSeconds != 24*60*60 {
		t.Errorf("api must keep its own minimum age, got %v", got)
	}
}

func TestCheckAndPullImages_SharedTagUpdatesTogether(t *testing.T) {
	c := setupStaleImage(t)
	stubPushTime(t, time.Now().Add(-48*time.Hour), nil)
	pulled, upped, tagged := stubUnitProject(t, composetypes.Services{
		"web":    serviceWith("ghcr.io/org/app:1.0"),
		"worker": serviceWith("ghcr.io/org/app:1.0"),
	})

	policy := ReleaseAgePolicy{MinimumAge: 24 * time.Hour, ServiceMinimumAge: map[string]time.Duration{"web": 0}}
	updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, policy)
	if err != nil || !updated {
		t.Fatalf("expected an update, got updated=%v err=%v", updated, err)
	}
	for _, update := range images {
		if update.Status != messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_UPDATED {
			t.Errorf("%s: status %v", update.Service, update.Status)
		}
	}
	pinned := "ghcr.io/org/app@" + newDigest
	for _, name := range []string{"web", "worker"} {
		if got := (*pulled).Services[name]; got.Image != pinned || got.PullPolicy != "" {
			t.Errorf("pulled %s as %q with pull policy %q, want %q", name, got.Image, got.PullPolicy, pinned)
		}
		if got := (*upped).Services[name]; got.Image != "ghcr.io/org/app:1.0" || got.PullPolicy != composetypes.PullPolicyNever {
			t.Errorf("compose up ran %s with %q and pull policy %q", name, got.Image, got.PullPolicy)
		}
	}
	if want := []string{pinned + " -> ghcr.io/org/app:1.0"}; !slices.Equal(*tagged, want) {
		t.Errorf("tagged %v, want %v", *tagged, want)
	}
}

// The images of pre_start hooks wait for the release age of their service, and
// compose must not pull them by their tag.
func TestCheckAndPullImages_ChecksPreStartHookImages(t *testing.T) {
	const migrate = "ghcr.io/org/migrate:latest"
	tests := []struct {
		name          string
		migratePushed time.Duration
		wantHookPull  bool
	}{
		{name: "young hook image waits", migratePushed: time.Hour},
		{name: "old hook image is pulled by digest", migratePushed: 48 * time.Hour, wantHookPull: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := setupStaleImage(t)
			stubPushTimes(t, map[string]time.Time{
				"ghcr.io/org/app:1.0": time.Now().Add(-48 * time.Hour),
				migrate:               time.Now().Add(-tt.migratePushed),
			})
			pulled, upped, tagged := stubUnitProject(t, composetypes.Services{
				"web": serviceWith("ghcr.io/org/app:1.0", migrate),
			})

			updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, ReleaseAgePolicy{MinimumAge: 24 * time.Hour})
			if err != nil || !updated {
				t.Fatalf("expected web to be updated, got updated=%v err=%v", updated, err)
			}
			if len(images) != 1 || images[0].Service != "web" || images[0].Image != "ghcr.io/org/app:1.0" {
				t.Errorf("expected only the service image to be reported, got %v", images)
			}

			var hookPulls []string
			for name, service := range (*pulled).Services {
				if len(service.PreStart) > 0 {
					t.Errorf("compose would pull the hook images of %s by their tag", name)
				}
				if name != "web" {
					hookPulls = append(hookPulls, service.Image)
				}
			}
			wantTags := []string{"ghcr.io/org/app@" + newDigest + " -> ghcr.io/org/app:1.0"}
			var wantHookPulls []string
			if tt.wantHookPull {
				pinned := "ghcr.io/org/migrate@" + newDigest
				wantHookPulls = []string{pinned}
				wantTags = append(wantTags, pinned+" -> "+migrate)
			}
			if !slices.Equal(hookPulls, wantHookPulls) {
				t.Errorf("pulled hook images %v, want %v", hookPulls, wantHookPulls)
			}
			slices.Sort(*tagged)
			if !slices.Equal(*tagged, wantTags) {
				t.Errorf("tagged %v, want %v", *tagged, wantTags)
			}
			if got := (*upped).Services["web"]; got.PullPolicy != composetypes.PullPolicyNever || len(got.PreStart) != 1 {
				t.Errorf("compose up must run the hook without pulling it, got pull policy %q and hooks %v", got.PullPolicy, got.PreStart)
			}
		})
	}
}

// A hook image that is also the image of another service waits for both.
func TestCheckAndPullImages_PreStartHookSharesTagWithService(t *testing.T) {
	const migrate = "ghcr.io/org/migrate:latest"
	c := setupStaleImage(t)
	stubPushTime(t, time.Now().Add(-48*time.Hour), nil)
	pulled, _, _ := stubUnitProject(t, composetypes.Services{
		"web":     serviceWith("ghcr.io/org/app:1.0", migrate),
		"migrate": serviceWith(migrate),
	})
	getLocalDigests = func(_ context.Context, _ client.APIClient, ref string) ([]string, error) {
		if ref == "ghcr.io/org/app:1.0" {
			return []string{"ghcr.io/org/app@" + newDigest}, nil
		}
		return []string{"ghcr.io/org/migrate@" + oldDigest}, nil
	}

	policy := ReleaseAgePolicy{ServiceMinimumAge: map[string]time.Duration{"web": 0, "migrate": 7 * 24 * time.Hour}}
	updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, policy)
	if err != nil || updated || *pulled != nil {
		t.Fatalf("expected the hook image to wait for migrate, got updated=%v err=%v pulled=%v", updated, err, *pulled != nil)
	}
	statuses := map[string]messages.ImageUpdateStatus{}
	for _, update := range images {
		statuses[update.Service] = update.Status
	}
	want := map[string]messages.ImageUpdateStatus{
		"web":     messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_UP_TO_DATE,
		"migrate": messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_WAITING,
	}
	if !maps.Equal(statuses, want) {
		t.Errorf("statuses = %v, want %v", statuses, want)
	}
}

// A hook image of a service that isn't updated is pulled as a service of its own.
func TestPullTargetProject_PullsHookOnlyUnits(t *testing.T) {
	project := &composetypes.Project{Name: "myapp", Services: composetypes.Services{
		"web":                       {Name: "web", ContainerSpec: composetypes.ContainerSpec{Image: "app:1", PullPolicy: composetypes.PullPolicyBuild}},
		"orca-cd-pre-start-image-0": {Name: "orca-cd-pre-start-image-0", ContainerSpec: composetypes.ContainerSpec{Image: "other:1"}},
	}}
	hookService := project.Services["web"]
	hookService.Image = "migrate:1"
	units := []*imageUnit{
		{ref: "app:1", uses: []*imageUse{{service: project.Services["web"]}}},
		{ref: "migrate:1", updated: true, uses: []*imageUse{{service: hookService, hook: true}}},
	}

	pull := pullTargetProject(project, units)
	if got := pull.Services["web"].PullPolicy; got != composetypes.PullPolicyNever {
		t.Errorf("web must not be pulled, got %q", got)
	}
	hook, ok := pull.Services["orca-cd-pre-start-image-1"]
	if !ok || hook.Image != "migrate:1" || hook.PullPolicy != composetypes.PullPolicyMissing {
		t.Errorf("expected the hook image to be pulled if missing, got %v", pull.Services)
	}
	if project.Services["web"].PullPolicy != composetypes.PullPolicyBuild {
		t.Error("the project itself must not change")
	}
}

func stubUpOptions(t *testing.T) *api.UpOptions {
	t.Helper()
	options := new(api.UpOptions)
	up := upProject
	upProject = func(ctx context.Context, compose api.Compose, project *composetypes.Project, opts api.UpOptions) error {
		*options = opts
		return up(ctx, compose, project, opts)
	}
	return options
}

func statusesOf(images []*messages.ImageUpdate) map[string]messages.ImageUpdateStatus {
	statuses := map[string]messages.ImageUpdateStatus{}
	for _, update := range images {
		statuses[update.Service] = update.Status
	}
	return statuses
}

func checkRecreated(t *testing.T, options *api.UpOptions, want ...string) {
	t.Helper()
	if !slices.Equal(options.Create.Services, want) {
		t.Errorf("recreated %v, want %v", options.Create.Services, want)
	}
	if options.Create.Recreate != api.RecreateForce || options.Create.RecreateDependencies != api.RecreateNever {
		t.Errorf("recreate policies = %q/%q, want force for the updated services and never for the others",
			options.Create.Recreate, options.Create.RecreateDependencies)
	}
}

// A service whose automatic updates are off reports its new image without
// being pulled or recreated.
func TestCheckAndPullImages_LeavesServicesWithoutAutomaticUpdates(t *testing.T) {
	c := setupStaleImage(t)
	_, upped, _ := stubUnitProject(t, composetypes.Services{
		"web":    serviceWith("ghcr.io/org/app:1.0"),
		"worker": serviceWith("ghcr.io/org/worker:1.0"),
		"db":     serviceWith("postgres:17"),
	})
	options := stubUpOptions(t)

	policy := ReleaseAgePolicy{AutoUpdateDisabledServices: []string{"worker", "db"}}
	updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, policy)
	if err != nil || !updated {
		t.Fatalf("expected web to be updated, got updated=%v err=%v", updated, err)
	}
	want := map[string]messages.ImageUpdateStatus{
		"web":    messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_UPDATED,
		"worker": messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_AVAILABLE,
		"db":     messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_AVAILABLE,
	}
	if got := statusesOf(images); !maps.Equal(got, want) {
		t.Errorf("statuses = %v, want %v", got, want)
	}
	for _, update := range images {
		if update.Service != "web" && (update.NewVersion != "1.1.0" || !strings.Contains(update.Reason, "turned off")) {
			t.Errorf("%s: expected the new version and why it isn't updated, got %+v", update.Service, update)
		}
	}
	checkRecreated(t, options, "web")
	if *upped == nil {
		t.Fatal("expected compose up")
	}
}

// Pulling a tag would also move it for a service whose automatic updates are
// off, and the next deploy would recreate that service from it, so every
// service of the tag keeps its image.
func TestCheckAndPullImages_SharedTagWithoutAutomaticUpdates(t *testing.T) {
	c := setupStaleImage(t)
	pulled, upped, _ := stubUnitProject(t, composetypes.Services{
		"web":    serviceWith("ghcr.io/org/app:1.0"),
		"worker": serviceWith("ghcr.io/org/app:1.0"),
	})

	updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, ReleaseAgePolicy{AutoUpdateDisabledServices: []string{"worker"}})
	if err != nil || updated || *pulled != nil || *upped != nil {
		t.Fatalf("expected nothing to be pulled, got updated=%v err=%v", updated, err)
	}
	for _, update := range images {
		if update.Status != messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_AVAILABLE || update.NewVersion != "1.1.0" {
			t.Errorf("%s: expected the new version to be available, got %+v", update.Service, update)
		}
		if update.Service == "web" && !strings.Contains(update.Reason, "service worker uses the same image tag") {
			t.Errorf("web reason = %q, want the service that holds it back", update.Reason)
		}
	}

	// A pull that names only web leaves the tag too.
	updated, images, err = c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, ReleaseAgePolicy{Services: []string{"web"}})
	if err != nil || updated {
		t.Fatalf("expected nothing to be pulled, got updated=%v err=%v", updated, err)
	}
	if got, want := statusesOf(images), map[string]messages.ImageUpdateStatus{
		"web":    messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_SKIPPED,
		"worker": messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_SKIPPED,
	}; !maps.Equal(got, want) {
		t.Errorf("statuses = %v, want %v", got, want)
	}
}

func TestCheckAndPullImages_NothingToUpdateWithoutAutomaticUpdates(t *testing.T) {
	c := setupStaleImage(t)
	pulled, upped, _ := stubUnitProject(t, composetypes.Services{"db": serviceWith("postgres:17")})

	updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, ReleaseAgePolicy{AutoUpdateDisabledServices: []string{"db"}})
	if err != nil || updated || *pulled != nil || *upped != nil {
		t.Fatalf("expected nothing to be pulled, got updated=%v err=%v", updated, err)
	}
	if got := statusesOf(images)["db"]; got != messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_AVAILABLE {
		t.Errorf("db status = %v, want available", got)
	}
}

// A pull that names a service updates it even when its automatic updates are
// off, and leaves the services it doesn't name.
func TestCheckAndPullImages_NamedServices(t *testing.T) {
	c := setupStaleImage(t)
	stubUnitProject(t, composetypes.Services{
		"web": serviceWith("ghcr.io/org/app:1.0"),
		"db":  serviceWith("postgres:17"),
	})
	options := stubUpOptions(t)

	policy := ReleaseAgePolicy{Services: []string{"db"}, AutoUpdateDisabledServices: []string{"db"}}
	updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, policy)
	if err != nil || !updated {
		t.Fatalf("expected db to be updated, got updated=%v err=%v", updated, err)
	}
	want := map[string]messages.ImageUpdateStatus{
		"web": messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_SKIPPED,
		"db":  messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_UPDATED,
	}
	if got := statusesOf(images); !maps.Equal(got, want) {
		t.Errorf("statuses = %v, want %v", got, want)
	}
	checkRecreated(t, options, "db")
}

// A named service without automatic updates that waits for its release age is
// updated by a later pull that doesn't name it, once its image is old enough.
func TestCheckAndPullImages_FinishesNamedWait(t *testing.T) {
	c := setupStaleImage(t)
	pushed := map[string]time.Time{"postgres:17": time.Now().Add(-time.Hour)}
	stubPushTimes(t, pushed)
	stubUnitProject(t, composetypes.Services{"db": serviceWith("postgres:17")})
	options := stubUpOptions(t)

	policy := ReleaseAgePolicy{MinimumAge: 24 * time.Hour, AutoUpdateDisabledServices: []string{"db"}}
	named := policy
	named.Services = []string{"db"}
	if updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, named); err != nil || updated ||
		statusesOf(images)["db"] != messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_WAITING {
		t.Fatalf("expected db to wait, got updated=%v images=%v err=%v", updated, images, err)
	}
	// Still too young: polling keeps it waiting instead of reporting it available.
	if images, _ := c.CheckImages(t.Context(), "app-1", "myapp", policy); statusesOf(images)["db"] != messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_WAITING {
		t.Fatalf("expected db to keep waiting, got %v", images)
	}

	pushed["postgres:17"] = time.Now().Add(-48 * time.Hour)
	if updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, policy); err != nil || !updated ||
		statusesOf(images)["db"] != messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_UPDATED {
		t.Fatalf("expected db to be updated, got updated=%v images=%v err=%v", updated, images, err)
	}
	checkRecreated(t, options, "db")
	if waiting := c.namedWaits("app-1"); len(waiting) != 0 {
		t.Errorf("expected the wait to be finished, still waiting for %v", waiting)
	}
	// Once updated, a newer image is left to the next named pull again.
	if images, _ := c.CheckImages(t.Context(), "app-1", "myapp", policy); statusesOf(images)["db"] != messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_AVAILABLE {
		t.Errorf("expected db to be available, got %v", images)
	}
}

// An image pull webhook only updates the services of the image it announced,
// also without a minimum release age.
func TestCheckAndPullImages_WebhookWithoutReleaseAge(t *testing.T) {
	c := setupStaleImage(t)
	stubUnitProject(t, composetypes.Services{
		"web":    serviceWith("ghcr.io/org/app:1.0"),
		"worker": serviceWith("ghcr.io/org/worker:1.0"),
	})
	options := stubUpOptions(t)

	policy := ReleaseAgePolicy{WebhookImages: []string{"ghcr.io/org/worker:1.0"}}
	updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, policy)
	if err != nil || !updated {
		t.Fatalf("expected worker to be updated, got updated=%v err=%v", updated, err)
	}
	want := map[string]messages.ImageUpdateStatus{
		"web":    messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_SKIPPED,
		"worker": messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_UPDATED,
	}
	if got := statusesOf(images); !maps.Equal(got, want) {
		t.Errorf("statuses = %v, want %v", got, want)
	}
	checkRecreated(t, options, "worker")
}

// Services held back by the release age keep running, and services sharing a
// namespace with an updated one are recreated with it.
func TestCheckAndPullImages_RecreatesOnlyUpdatedServices(t *testing.T) {
	c := setupStaleImage(t)
	stubPushTimes(t, map[string]time.Time{"ghcr.io/org/worker:1.0": time.Now().Add(-time.Hour)})
	sidecar := serviceWith("ghcr.io/org/sidecar:1.0")
	sidecar.NetworkMode = "service:web"
	stubUnitProject(t, composetypes.Services{
		"web":     serviceWith("ghcr.io/org/app:1.0"),
		"worker":  serviceWith("ghcr.io/org/worker:1.0"),
		"sidecar": sidecar,
	})
	options := stubUpOptions(t)

	policy := ReleaseAgePolicy{MinimumAge: 24 * time.Hour, ServiceMinimumAge: map[string]time.Duration{"web": 0},
		AutoUpdateDisabledServices: []string{"sidecar"}}
	updated, images, err := c.CheckAndPullImages(t.Context(), "app-1", "myapp", false, policy)
	if err != nil || !updated {
		t.Fatalf("expected web to be updated, got updated=%v err=%v", updated, err)
	}
	if got := statusesOf(images)["worker"]; got != messages.ImageUpdateStatus_IMAGE_UPDATE_STATUS_WAITING {
		t.Errorf("worker status = %v, want waiting", got)
	}
	checkRecreated(t, options, "sidecar", "web")
}

func TestRecreatedServices_FollowsSharedNamespacesAndVolumes(t *testing.T) {
	project := &composetypes.Project{Services: composetypes.Services{}}
	add := func(name string, configure func(*composetypes.ServiceConfig)) {
		service := composetypes.ServiceConfig{Name: name}
		configure(&service)
		project.Services[name] = service
	}
	add("web", func(*composetypes.ServiceConfig) {})
	add("ipc", func(s *composetypes.ServiceConfig) { s.Ipc = "service:web" })
	add("pid", func(s *composetypes.ServiceConfig) { s.Pid = "service:ipc" })
	add("data", func(s *composetypes.ServiceConfig) { s.VolumesFrom = []string{"pid:ro"} })
	add("external", func(s *composetypes.ServiceConfig) { s.VolumesFrom = []string{"container:web"} })
	add("other", func(s *composetypes.ServiceConfig) { s.NetworkMode = "host" })

	units := []*imageUnit{{uses: []*imageUse{{service: project.Services["web"]}}}}
	if got, want := recreatedServices(project, units), []string{"data", "ipc", "pid", "web"}; !slices.Equal(got, want) {
		t.Errorf("recreatedServices() = %v, want %v", got, want)
	}
}
