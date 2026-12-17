package selfupdate

import (
	"context"
	"net/netip"
	"strings"
	"sync"
	"testing"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/compose/v5/pkg/api"
	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

const (
	testOldID    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testRef      = "ghcr.io/orcacd/agent:latest"
	testOldImage = "sha256:oldimage"
)

// baseContainer is the agent container Compose created.
func baseContainer() container.InspectResponse {
	return container.InspectResponse{
		ID:   testOldID,
		Name: "/orca-agent",
		Config: &container.Config{
			Hostname: testOldID[:12],
			Image:    testRef,
			Labels: map[string]string{
				"org.opencontainers.image.version": "1.0.0",
				api.ProjectLabel:                   "orca",
				api.ServiceLabel:                   "agent",
				api.OneoffLabel:                    "False",
				api.WorkingDirLabel:                "/srv/orca",
				api.ConfigFilesLabel:               "/srv/orca/compose.yaml",
			},
		},
		HostConfig: &container.HostConfig{
			NetworkMode: "bridge",
			Binds:       []string{"/var/run/docker.sock:/var/run/docker.sock"},
		},
		NetworkSettings: &container.NetworkSettings{
			Networks: map[string]*network.EndpointSettings{"bridge": {NetworkID: "n1", IPAddress: netip.MustParseAddr("172.17.0.2")}},
		},
	}
}

type fakeContainer struct {
	inspect container.InspectResponse
}

// fakeDocker is an in-memory Docker daemon. Errors are injected by method name.
type fakeDocker struct {
	mu         sync.Mutex
	containers map[string]*fakeContainer
	images     map[string]client.ImageInspectResult
	calls      []string
	fail       map[string]error
}

func newFakeDocker() *fakeDocker {
	return &fakeDocker{
		containers: map[string]*fakeContainer{},
		images:     map[string]client.ImageInspectResult{},
		fail:       map[string]error{},
	}
}

func (f *fakeDocker) addContainer(c container.InspectResponse) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.containers[c.ID] = &fakeContainer{inspect: c}
}

func (f *fakeDocker) oldAgent() *fakeContainer {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.containers[testOldID]
}

func (f *fakeDocker) ContainerInspect(_ context.Context, ref string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "ContainerInspect:"+ref)
	if err, ok := f.fail["ContainerInspect"]; ok {
		return client.ContainerInspectResult{}, err
	}
	c, ok := f.containers[ref]
	if !ok {
		return client.ContainerInspectResult{}, cerrdefs.ErrNotFound.WithMessage("no such container: " + ref)
	}
	return client.ContainerInspectResult{Container: c.inspect}, nil
}

func (f *fakeDocker) ImageInspect(_ context.Context, ref string, _ ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "ImageInspect:"+ref)
	if err, ok := f.fail["ImageInspect"]; ok {
		return client.ImageInspectResult{}, err
	}
	image, ok := f.images[ref]
	if !ok {
		return client.ImageInspectResult{}, cerrdefs.ErrNotFound.WithMessage("no such image: " + ref)
	}
	return image, nil
}

func (f *fakeDocker) callCount(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, call := range f.calls {
		if strings.HasPrefix(call, prefix) {
			n++
		}
	}
	return n
}

func imageResult(id string, labels map[string]string) client.ImageInspectResult {
	var result client.ImageInspectResult
	result.ID = id
	result.Config = &dockerspec.DockerOCIImageConfig{}
	result.Config.Labels = labels
	return result
}

type scenario struct {
	t      *testing.T
	docker *fakeDocker
}

// newScenario is a Compose-managed agent container running a pulled image.
func newScenario(t *testing.T) *scenario {
	t.Helper()
	f := newFakeDocker()
	f.images[testOldImage] = imageResult(testOldImage, nil)

	old := baseContainer()
	old.Image = testOldImage
	f.addContainer(old)
	return &scenario{t: t, docker: f}
}
