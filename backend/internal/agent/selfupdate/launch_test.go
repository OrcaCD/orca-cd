package selfupdate

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

func agentContainer() container.InspectResponse {
	self := baseContainer()
	self.Image = testOldImage
	self.Config.Env = []string{
		"HUB_URL=wss://hub",
		"AUTH_TOKEN=secret",
		"APP_SECRET=hub-secret",
		"DOCKER_API_VERSION=1.44",
		"DOCKER_HOST=unix:///var/run/docker.sock",
		"DEPLOYMENTS_DIR=/deployments",
	}
	self.Config.User = "0:999"
	self.HostConfig.SecurityOpt = []string{"label=disable"}
	self.HostConfig.CapDrop = []string{"ALL"}
	self.HostConfig.CapAdd = []string{"CHOWN"}
	self.HostConfig.GroupAdd = []string{"999"}
	self.HostConfig.ReadonlyRootfs = true
	self.HostConfig.Tmpfs = map[string]string{"/tmp": ""}
	self.HostConfig.PortBindings = network.PortMap{network.MustParsePort("8090/tcp"): nil}
	self.Mounts = []container.MountPoint{
		{Type: mount.TypeBind, Source: "/var/run/docker.sock", Destination: "/var/run/docker.sock", RW: true},
		{Type: mount.TypeBind, Source: "/srv/deployments", Destination: "/deployments", RW: true},
		{Type: mount.TypeVolume, Name: "state", Destination: "/state", RW: true},
	}
	return self
}

func testParams() Params {
	return Params{
		RequestID: testRequest,
		Compose: ComposeProject{
			Name:        "orca",
			Service:     "agent",
			WorkingDir:  "/srv/orca",
			ConfigFiles: []string{"/srv/orca/compose.yaml", "/srv/orca/compose.override.yaml"},
			EnvFiles:    []string{"/srv/orca/agent.env"},
		},
		ImageRef:   testRef,
		OldImageID: testOldImage,
		NewImageID: testImgNew,
	}
}

func TestBuildUpdaterSpec_Basics(t *testing.T) {
	spec := BuildUpdaterSpec(agentContainer(), testParams(), nil)

	if spec.Name != UpdaterContainerName {
		t.Errorf("name = %q", spec.Name)
	}
	cfg := spec.Config
	if cfg.Image != testImgNew {
		t.Errorf("image = %q, want the new image", cfg.Image)
	}
	if cfg.Labels[UpdaterLabel] != testRequest {
		t.Errorf("labels = %v", cfg.Labels)
	}
	if cfg.Healthcheck == nil || !slices.Equal(cfg.Healthcheck.Test, []string{"NONE"}) {
		t.Errorf("healthcheck = %+v, want it disabled", cfg.Healthcheck)
	}
	if cfg.User != "0:999" {
		t.Errorf("user = %q", cfg.User)
	}
	hostConfig := spec.HostConfig
	if hostConfig.RestartPolicy.Name != container.RestartPolicyOnFailure || hostConfig.RestartPolicy.MaximumRetryCount != 5 {
		t.Errorf("restart policy = %+v", hostConfig.RestartPolicy)
	}
	if hostConfig.AutoRemove {
		t.Error("the updater must not be removed on exit, its log holds the result")
	}
	if hostConfig.LogConfig.Type != "json-file" {
		t.Errorf("log driver = %q, the result is read from the log", hostConfig.LogConfig.Type)
	}
}

func TestBuildUpdaterSpec_Arguments(t *testing.T) {
	params := testParams()

	got := BuildUpdaterSpec(agentContainer(), params, nil).Config.Cmd

	if len(got) != 3 || got[0] != "self-update" || got[1] != "--params" {
		t.Fatalf("cmd = %v, want the subcommand with its parameters", got)
	}
	var decoded Params
	if err := json.Unmarshal([]byte(got[2]), &decoded); err != nil {
		t.Fatalf("the parameters are not JSON: %v", err)
	}
	if !reflect.DeepEqual(decoded, params) {
		t.Errorf("params = %+v, want %+v", decoded, params)
	}
}

func TestBuildUpdaterSpec_HasNoSecrets(t *testing.T) {
	cfg := BuildUpdaterSpec(agentContainer(), testParams(), nil).Config

	for _, env := range cfg.Env {
		if env != "DOCKER_API_VERSION=1.44" && env != "DOCKER_HOST=unix:///var/run/docker.sock" {
			t.Errorf("unexpected variable %q", env)
		}
	}
	if len(cfg.Env) != 2 {
		t.Errorf("env = %v, want only the Docker connection", cfg.Env)
	}
}

func TestBuildUpdaterSpec_OnlyTheDockerSocketAndTheProjectAreMounted(t *testing.T) {
	spec := BuildUpdaterSpec(agentContainer(), testParams(), nil)

	want := []mount.Mount{
		{Type: mount.TypeBind, Source: "/var/run/docker.sock", Target: "/var/run/docker.sock"},
		{Type: mount.TypeBind, Source: "/srv/orca", Target: "/srv/orca", ReadOnly: true},
	}
	if !slices.Equal(spec.HostConfig.Mounts, want) {
		t.Errorf("mounts = %+v, want %+v", spec.HostConfig.Mounts, want)
	}
	if len(spec.HostConfig.Binds) != 0 || len(spec.HostConfig.PortBindings) != 0 || len(spec.HostConfig.VolumesFrom) != 0 {
		t.Errorf("host config = %+v", spec.HostConfig)
	}
}

func TestProjectMounts(t *testing.T) {
	tests := []struct {
		name    string
		project ComposeProject
		want    []string
	}{
		{
			name:    "everything in the working directory",
			project: ComposeProject{WorkingDir: "/srv/orca", ConfigFiles: []string{"/srv/orca/compose.yaml"}, EnvFiles: []string{"/srv/orca/.env"}},
			want:    []string{"/srv/orca"},
		},
		{
			name: "files elsewhere",
			project: ComposeProject{
				WorkingDir:  "/srv/orca",
				ConfigFiles: []string{"/srv/orca/compose.yaml", "/opt/shared/base.yaml"},
				EnvFiles:    []string{"/etc/orca/agent.env"},
			},
			want: []string{"/etc/orca", "/opt/shared", "/srv/orca"},
		},
		{
			name:    "nested directories are mounted separately",
			project: ComposeProject{WorkingDir: "/srv/orca/agent", ConfigFiles: []string{"/srv/orca/compose.yaml"}},
			want:    []string{"/srv/orca", "/srv/orca/agent"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, m := range projectMounts(tt.project) {
				if m.Type != mount.TypeBind || m.Source != m.Target || !m.ReadOnly {
					t.Errorf("mount = %+v, want a read-only bind at the same path", m)
				}
				got = append(got, m.Source)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("mounts = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuildUpdaterSpec_PointsTheDockerCLIToTheRegistryCredentials(t *testing.T) {
	credentials := []byte(`{"auths":{}}`)

	spec := BuildUpdaterSpec(agentContainer(), testParams(), credentials)

	if !slices.Contains(spec.Config.Env, "DOCKER_CONFIG=/run/secrets/docker") {
		t.Errorf("env = %v", spec.Config.Env)
	}
	if string(spec.Credentials) != string(credentials) {
		t.Errorf("credentials = %q", spec.Credentials)
	}
	if spec.HostConfig.ReadonlyRootfs {
		t.Error("Docker can't copy the credentials into a container with a read-only root")
	}
}

func TestBuildUpdaterSpec_WithoutCredentialsKeepsTheReadOnlyRoot(t *testing.T) {
	spec := BuildUpdaterSpec(agentContainer(), testParams(), nil)

	for _, variable := range spec.Config.Env {
		if strings.HasPrefix(variable, "DOCKER_CONFIG=") {
			t.Errorf("env = %v", spec.Config.Env)
		}
	}
	if !spec.HostConfig.ReadonlyRootfs || spec.Credentials != nil {
		t.Errorf("read-only = %v, credentials = %q", spec.HostConfig.ReadonlyRootfs, spec.Credentials)
	}
}

func TestCredentialsArchive(t *testing.T) {
	archive, err := credentialsArchive([]byte("secret"))
	if err != nil {
		t.Fatalf("credentialsArchive: %v", err)
	}

	reader := tar.NewReader(archive)
	var got []string
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		got = append(got, header.Name)
		if header.Name == "run/secrets/docker/config.json" {
			content, _ := io.ReadAll(reader)
			if string(content) != "secret" || header.Mode != 0o600 || header.Uid != 0 {
				t.Errorf("file = %q mode %o uid %d, want the content readable by root only", content, header.Mode, header.Uid)
			}
		}
	}
	if !slices.Equal(got, []string{"run/secrets/docker/", "run/secrets/docker/config.json"}) {
		t.Errorf("entries = %v", got)
	}
}

func TestBuildUpdaterSpec_KeepsSecurityOptions(t *testing.T) {
	hostConfig := BuildUpdaterSpec(agentContainer(), testParams(), nil).HostConfig

	if !slices.Equal(hostConfig.SecurityOpt, []string{"label=disable"}) ||
		!slices.Equal(hostConfig.CapDrop, []string{"ALL"}) ||
		!slices.Equal(hostConfig.CapAdd, []string{"CHOWN"}) ||
		!slices.Equal(hostConfig.GroupAdd, []string{"999"}) ||
		!hostConfig.ReadonlyRootfs || hostConfig.Tmpfs["/tmp"] != "" || len(hostConfig.Tmpfs) != 1 {
		t.Errorf("host config = %+v", hostConfig)
	}
}

func TestBuildUpdaterSpec_SocketProxyJoinsTheNetworks(t *testing.T) {
	self := agentContainer()
	self.Config.Env = []string{"DOCKER_HOST=tcp://proxy:2375", "AUTH_TOKEN=secret"}
	self.Mounts = nil
	self.HostConfig.NetworkMode = "app_default"
	self.NetworkSettings.Networks = map[string]*network.EndpointSettings{
		"app_default": {NetworkID: "n1", Aliases: []string{"agent"}},
		"proxy":       {NetworkID: "n2"},
	}

	spec := BuildUpdaterSpec(self, testParams(), nil)

	if spec.HostConfig.NetworkMode != "app_default" {
		t.Errorf("network mode = %q", spec.HostConfig.NetworkMode)
	}
	endpoints := spec.NetworkingConfig.EndpointsConfig
	if len(endpoints) != 2 || endpoints["app_default"] == nil || endpoints["proxy"] == nil {
		t.Fatalf("endpoints = %v", endpoints)
	}
	if len(endpoints["app_default"].Aliases) != 0 {
		t.Errorf("aliases = %v, the updater must not take over the agent's name", endpoints["app_default"].Aliases)
	}
	if len(spec.HostConfig.Mounts) != 1 || spec.HostConfig.Mounts[0].Source != "/srv/orca" {
		t.Errorf("mounts = %+v, want only the project", spec.HostConfig.Mounts)
	}
}

func TestBuildUpdaterSpec_UnixSocketNeedsNoNetwork(t *testing.T) {
	self := agentContainer()
	self.HostConfig.NetworkMode = "app_default"
	self.NetworkSettings.Networks = map[string]*network.EndpointSettings{"app_default": {NetworkID: "n1"}}

	spec := BuildUpdaterSpec(self, testParams(), nil)

	if spec.HostConfig.NetworkMode != "" || spec.NetworkingConfig != nil {
		t.Errorf("network = %q %+v", spec.HostConfig.NetworkMode, spec.NetworkingConfig)
	}
}

func TestBuildUpdaterSpec_DoesNotModifyTheAgentContainer(t *testing.T) {
	self := agentContainer()
	BuildUpdaterSpec(self, testParams(), []byte("{}"))

	if len(self.Config.Env) != 6 || len(self.HostConfig.Tmpfs) != 1 {
		t.Error("the agent container was modified")
	}
}
