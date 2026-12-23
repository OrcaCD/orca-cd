package selfupdate

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/netip"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compose-spec/compose-go/v2/types"
	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/jsonstream"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

const (
	testOldID  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testImgNew = "sha256:newimage"
)

// baseContainer is the agent container Compose created.
func baseContainer() container.InspectResponse {
	return container.InspectResponse{
		ID:   testOldID,
		Name: "/orca-agent",
		Config: &container.Config{
			Hostname: testOldID[:12],
			Image:    "ghcr.io/orcacd/agent:latest",
			Env:      []string{"PATH=/usr/bin", "HUB_URL=wss://hub", "AUTH_TOKEN=secret"},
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
			NetworkMode:   "bridge",
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
			Binds:         []string{"/var/run/docker.sock:/var/run/docker.sock"},
		},
		NetworkSettings: &container.NetworkSettings{
			Networks: map[string]*network.EndpointSettings{"bridge": {NetworkID: "n1", IPAddress: netip.MustParseAddr("172.17.0.2")}},
		},
	}
}

type fakeContainer struct {
	inspect   container.InspectResponse
	running   bool
	exitCode  int
	logs      string
	files     map[string][]byte
	fileModes map[string]int64
}

// fakeDocker is an in-memory Docker daemon. Errors are injected by method name,
// optionally with the container reference it is called with ("ContainerStart:<id>").
type fakeDocker struct {
	mu         sync.Mutex
	containers map[string]*fakeContainer
	images     map[string]client.ImageInspectResult
	calls      []string
	fail       map[string]error
	nextID     int
	// healthExits are the exit codes of the next health checks, then healthExit applies.
	healthExits []int
	healthExit  int
	execs       map[string][]string
	pullErr     error
	pulled      map[string]client.ImageInspectResult
	removedImgs []string
	// onStart runs when a container starts, to simulate its behaviour.
	onStart func(f *fakeDocker, c *fakeContainer)
}

func newFakeDocker() *fakeDocker {
	return &fakeDocker{
		containers: map[string]*fakeContainer{},
		images:     map[string]client.ImageInspectResult{},
		fail:       map[string]error{},
		execs:      map[string][]string{},
	}
}

func (f *fakeDocker) addContainer(c container.InspectResponse, running bool) *fakeContainer {
	f.mu.Lock()
	defer f.mu.Unlock()
	if c.State == nil {
		c.State = &container.State{}
	}
	c.State.Running = running
	fc := &fakeContainer{inspect: c, running: running, files: map[string][]byte{}}
	f.containers[c.ID] = fc
	return fc
}

func (f *fakeDocker) newID() string {
	f.nextID++
	return fmt.Sprintf("%064d", f.nextID)
}

func (f *fakeDocker) record(method string, ref string) error {
	f.calls = append(f.calls, method+":"+ref)
	if err, ok := f.fail[method+":"+ref]; ok {
		return err
	}
	if err, ok := f.fail[method]; ok {
		return err
	}
	return nil
}

// called returns the recorded calls of a method.
func (f *fakeDocker) called(method string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, call := range f.calls {
		if rest, ok := strings.CutPrefix(call, method+":"); ok {
			out = append(out, rest)
		}
	}
	return out
}

func (f *fakeDocker) lookup(ref string) (*fakeContainer, bool) {
	if c, ok := f.containers[ref]; ok {
		return c, true
	}
	for _, c := range f.containers {
		if c.inspect.Name == "/"+strings.TrimPrefix(ref, "/") {
			return c, true
		}
	}
	return nil, false
}

func notFound(ref string) error {
	return cerrdefs.ErrNotFound.WithMessage("no such container: " + ref)
}

func (f *fakeDocker) snapshot(c *fakeContainer) container.InspectResponse {
	out := c.inspect
	state := *c.inspect.State
	state.Running = c.running
	state.ExitCode = c.exitCode
	if c.running {
		state.Status = container.StateRunning
	} else {
		state.Status = container.StateExited
	}
	out.State = &state
	return out
}

func (f *fakeDocker) ContainerInspect(_ context.Context, ref string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ContainerInspect", ref); err != nil {
		return client.ContainerInspectResult{}, err
	}
	c, ok := f.lookup(ref)
	if !ok {
		return client.ContainerInspectResult{}, notFound(ref)
	}
	return client.ContainerInspectResult{Container: f.snapshot(c)}, nil
}

func (f *fakeDocker) ContainerCreate(_ context.Context, options client.ContainerCreateOptions) (client.ContainerCreateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ContainerCreate", options.Name); err != nil {
		return client.ContainerCreateResult{}, err
	}
	for _, c := range f.containers {
		if c.inspect.Name == "/"+options.Name {
			return client.ContainerCreateResult{}, cerrdefs.ErrConflict.WithMessage("name in use: " + options.Name)
		}
	}
	id := f.newID()
	imageID := options.Config.Image
	if image, ok := f.images[options.Config.Image]; ok {
		imageID = image.ID
	}
	f.containers[id] = &fakeContainer{
		inspect: container.InspectResponse{
			ID:         id,
			Name:       "/" + options.Name,
			Image:      imageID,
			Config:     options.Config,
			HostConfig: options.HostConfig,
			State:      &container.State{},
		},
		files: map[string][]byte{},
	}
	return client.ContainerCreateResult{ID: id}, nil
}

func (f *fakeDocker) ContainerStart(_ context.Context, ref string, _ client.ContainerStartOptions) (client.ContainerStartResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ContainerStart", ref); err != nil {
		return client.ContainerStartResult{}, err
	}
	c, ok := f.lookup(ref)
	if !ok {
		return client.ContainerStartResult{}, notFound(ref)
	}
	c.running = true
	if f.onStart != nil {
		f.onStart(f, c)
	}
	return client.ContainerStartResult{}, nil
}

func (f *fakeDocker) ContainerRemove(_ context.Context, ref string, _ client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ContainerRemove", ref); err != nil {
		return client.ContainerRemoveResult{}, err
	}
	c, ok := f.lookup(ref)
	if !ok {
		return client.ContainerRemoveResult{}, notFound(ref)
	}
	delete(f.containers, c.inspect.ID)
	return client.ContainerRemoveResult{}, nil
}

func (f *fakeDocker) ContainerList(_ context.Context, options client.ContainerListOptions) (client.ContainerListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ContainerList", ""); err != nil {
		return client.ContainerListResult{}, err
	}
	var items []container.Summary
	for _, c := range f.containers {
		match := true
		for label := range options.Filters["label"] {
			key, value, hasValue := strings.Cut(label, "=")
			got, ok := c.inspect.Config.Labels[key]
			if !ok || (hasValue && got != value) {
				match = false
			}
		}
		if !match || (!options.All && !c.running) {
			continue
		}
		state := container.StateExited
		if c.running {
			state = container.StateRunning
		}
		items = append(items, container.Summary{
			ID:      c.inspect.ID,
			Names:   []string{c.inspect.Name},
			Labels:  c.inspect.Config.Labels,
			ImageID: c.inspect.Image,
			State:   state,
		})
	}
	return client.ContainerListResult{Items: items}, nil
}

func (f *fakeDocker) ContainerLogs(_ context.Context, ref string, _ client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ContainerLogs", ref); err != nil {
		return nil, err
	}
	c, ok := f.lookup(ref)
	if !ok {
		return nil, notFound(ref)
	}
	// The multiplexed stream has an 8 byte header: stream, 3 zero bytes, big-endian size.
	var buf bytes.Buffer
	header := []byte{byte(stdcopy.Stdout), 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(header[4:], uint32(len(c.logs))) //nolint:gosec // short test log
	buf.Write(header)
	buf.WriteString(c.logs)
	return io.NopCloser(&buf), nil
}

// CopyToContainer stores the files of the archive, like Docker unless the
// container has a read-only root.
func (f *fakeDocker) CopyToContainer(_ context.Context, ref string, options client.CopyToContainerOptions) (client.CopyToContainerResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("CopyToContainer", ref); err != nil {
		return client.CopyToContainerResult{}, err
	}
	c, ok := f.lookup(ref)
	if !ok {
		return client.CopyToContainerResult{}, notFound(ref)
	}
	if c.inspect.HostConfig != nil && c.inspect.HostConfig.ReadonlyRootfs {
		return client.CopyToContainerResult{}, errors.New("container rootfs is marked read-only")
	}
	if c.fileModes == nil {
		c.fileModes = map[string]int64{}
	}
	reader := tar.NewReader(options.Content)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return client.CopyToContainerResult{}, nil
		}
		if err != nil {
			return client.CopyToContainerResult{}, err
		}
		content, err := io.ReadAll(reader)
		if err != nil {
			return client.CopyToContainerResult{}, err
		}
		if header.Typeflag == tar.TypeReg {
			// The fake keeps the files in maps, nothing is written to disk.
			name := path.Join(options.DestinationPath, header.Name) //nolint:gosec // in-memory only
			c.files[name], c.fileModes[name] = content, header.Mode
		}
	}
}

func (f *fakeDocker) ExecCreate(_ context.Context, ref string, options client.ExecCreateOptions) (client.ExecCreateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ExecCreate", ref); err != nil {
		return client.ExecCreateResult{}, err
	}
	f.nextID++
	id := fmt.Sprintf("exec%d", f.nextID)
	f.execs[id] = options.Cmd
	return client.ExecCreateResult{ID: id}, nil
}

func (f *fakeDocker) ExecStart(_ context.Context, id string, _ client.ExecStartOptions) (client.ExecStartResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ExecStart", id); err != nil {
		return client.ExecStartResult{}, err
	}
	return client.ExecStartResult{}, nil
}

func (f *fakeDocker) ExecInspect(_ context.Context, id string, _ client.ExecInspectOptions) (client.ExecInspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ExecInspect", id); err != nil {
		return client.ExecInspectResult{}, err
	}
	exit := f.healthExit
	if len(f.healthExits) > 0 {
		exit, f.healthExits = f.healthExits[0], f.healthExits[1:]
	}
	return client.ExecInspectResult{ID: id, ExitCode: exit}, nil
}

func (f *fakeDocker) ImageInspect(_ context.Context, ref string, _ ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ImageInspect", ref); err != nil {
		return client.ImageInspectResult{}, err
	}
	image, ok := f.images[ref]
	if !ok {
		return client.ImageInspectResult{}, cerrdefs.ErrNotFound.WithMessage("no such image: " + ref)
	}
	return image, nil
}

func (f *fakeDocker) ImageTag(_ context.Context, options client.ImageTagOptions) (client.ImageTagResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ImageTag", options.Source+"->"+options.Target); err != nil {
		return client.ImageTagResult{}, err
	}
	image, ok := f.images[options.Source]
	if !ok {
		return client.ImageTagResult{}, cerrdefs.ErrNotFound.WithMessage("no such image: " + options.Source)
	}
	f.images[options.Target] = image
	return client.ImageTagResult{}, nil
}

func (f *fakeDocker) ImageRemove(_ context.Context, ref string, _ client.ImageRemoveOptions) (client.ImageRemoveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ImageRemove", ref); err != nil {
		return client.ImageRemoveResult{}, err
	}
	f.removedImgs = append(f.removedImgs, ref)
	return client.ImageRemoveResult{}, nil
}

func (f *fakeDocker) ImagePull(_ context.Context, ref string, _ client.ImagePullOptions) (client.ImagePullResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.record("ImagePull", ref); err != nil {
		return nil, err
	}
	if f.pullErr != nil {
		return nil, f.pullErr
	}
	if image, ok := f.pulled[ref]; ok {
		f.images[ref] = image
		f.images[image.ID] = image
	}
	return fakePull{}, nil
}

type fakePull struct{}

func (fakePull) Read([]byte) (int, error) { return 0, io.EOF }
func (fakePull) Close() error             { return nil }
func (fakePull) JSONMessages(context.Context) iter.Seq2[jsonstream.Message, error] {
	return func(func(jsonstream.Message, error) bool) {}
}
func (fakePull) Wait(context.Context) error { return nil }

var _ API = (*fakeDocker)(nil)

// names returns the names of all containers, sorted.
func (f *fakeDocker) names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var names []string
	for _, c := range f.containers {
		names = append(names, strings.TrimPrefix(c.inspect.Name, "/"))
	}
	slices.Sort(names)
	return names
}

func (f *fakeDocker) get(name string) *fakeContainer {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, _ := f.lookup(name)
	return c
}

func (f *fakeDocker) oldAgent() *fakeContainer {
	return f.get(testOldID)
}

// replaceService does what Compose does to a service container it recreates:
// the container of the service is replaced by one that has the same name and
// runs the image the reference points to.
func (f *fakeDocker) replaceService(project, service, imageRef string) *fakeContainer {
	f.mu.Lock()
	defer f.mu.Unlock()
	var template container.InspectResponse
	for id, c := range f.containers {
		labels := c.inspect.Config.Labels
		if labels[api.ProjectLabel] == project && labels[api.ServiceLabel] == service && c.running {
			template = c.inspect
			delete(f.containers, id)
		}
	}
	if template.Config == nil {
		template = baseContainer()
	}
	config := *template.Config
	template.Config = &config
	template.ID = f.newID()
	template.Image = f.images[imageRef].ID
	template.State = &container.State{}
	created := &fakeContainer{inspect: template, running: true, files: map[string][]byte{}}
	f.containers[template.ID] = created
	return created
}

// fakeCompose stands in for Docker Compose: it loads the project with the one
// service the scenario has, and recreates that service on Up.
type fakeCompose struct {
	docker  *fakeDocker
	project string
	service types.ServiceConfig

	loads      []api.ProjectLoadOptions
	ups        []api.UpOptions
	upImages   []string
	upServices []types.ServiceConfig
	loadErr    error
	// upHook can take the place of the recreation. It reports whether it did.
	upHook func(n int) (handled bool, err error)
	// afterUp can change the container that Up created, e.g. to make it crash.
	afterUp func(n int, created *fakeContainer)
}

func (c *fakeCompose) LoadProject(_ context.Context, options api.ProjectLoadOptions) (*types.Project, error) {
	c.loads = append(c.loads, options)
	if c.loadErr != nil {
		return nil, c.loadErr
	}
	return &types.Project{
		Name:     options.ProjectName,
		Services: types.Services{c.service.Name: c.service},
	}, nil
}

func (c *fakeCompose) Up(_ context.Context, project *types.Project, options api.UpOptions) error {
	c.ups = append(c.ups, options)
	service := project.Services[c.service.Name]
	c.upImages = append(c.upImages, service.Image)
	c.upServices = append(c.upServices, service)
	n := len(c.ups)
	if c.upHook != nil {
		if handled, err := c.upHook(n); handled {
			return err
		}
	}
	created := c.docker.replaceService(c.project, c.service.Name, service.Image)
	if c.afterUp != nil {
		c.afterUp(n, created)
	}
	return nil
}

var _ Compose = (*fakeCompose)(nil)

func waitUntil(t interface {
	Helper()
	Fatalf(string, ...any)
}, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
