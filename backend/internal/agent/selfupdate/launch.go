package selfupdate

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
)

const updaterRestartRetries = 5

var dockerEnvVars = []string{"DOCKER_HOST", "DOCKER_API_VERSION"}

// updaterConfigDir is where Compose puts the registry credentials
const updaterConfigDir = "/run/secrets/docker"

// UpdaterSpec is the short-lived container the agent starts to recreate the agent
// service. It outlives the old agent and exits once the new one is verified.
type UpdaterSpec struct {
	Name             string
	Config           *container.Config
	HostConfig       *container.HostConfig
	NetworkingConfig *network.NetworkingConfig
	Credentials      []byte
}

func BuildUpdaterSpec(self container.InspectResponse, params Params, credentials []byte) UpdaterSpec {
	var env []string
	dockerHost := ""
	for _, variable := range self.Config.Env {
		name, value, _ := strings.Cut(variable, "=")
		if slices.Contains(dockerEnvVars, name) {
			env = append(env, variable)
		}
		if name == "DOCKER_HOST" {
			dockerHost = value
		}
	}

	hostConfig := &container.HostConfig{
		RestartPolicy:  container.RestartPolicy{Name: container.RestartPolicyOnFailure, MaximumRetryCount: updaterRestartRetries},
		LogConfig:      container.LogConfig{Type: "json-file"},
		SecurityOpt:    slices.Clone(self.HostConfig.SecurityOpt),
		CapAdd:         slices.Clone(self.HostConfig.CapAdd),
		CapDrop:        slices.Clone(self.HostConfig.CapDrop),
		GroupAdd:       slices.Clone(self.HostConfig.GroupAdd),
		Privileged:     self.HostConfig.Privileged,
		ReadonlyRootfs: self.HostConfig.ReadonlyRootfs,
		UsernsMode:     self.HostConfig.UsernsMode,
		Tmpfs:          maps.Clone(self.HostConfig.Tmpfs),
	}
	if len(credentials) > 0 {
		env = append(env, "DOCKER_CONFIG="+updaterConfigDir)
		// Docker can't copy into a read-only root.
		hostConfig.ReadonlyRootfs = false
	}
	for _, point := range self.Mounts {
		if point.Type == mount.TypeBind && isDockerSocket(point) {
			hostConfig.Mounts = append(hostConfig.Mounts, mount.Mount{
				Type:     mount.TypeBind,
				Source:   point.Source,
				Target:   point.Destination,
				ReadOnly: !point.RW,
			})
		}
	}
	hostConfig.Mounts = append(hostConfig.Mounts, projectMounts(params.Compose)...)

	var networking *network.NetworkingConfig
	if strings.HasPrefix(dockerHost, "tcp://") && self.NetworkSettings != nil && len(self.NetworkSettings.Networks) > 0 {
		networking = &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{}}
		for name := range self.NetworkSettings.Networks {
			networking.EndpointsConfig[name] = &network.EndpointSettings{}
		}
		hostConfig.NetworkMode = self.HostConfig.NetworkMode
		if _, ok := networking.EndpointsConfig[string(hostConfig.NetworkMode)]; !ok {
			hostConfig.NetworkMode = container.NetworkMode(slices.Sorted(maps.Keys(networking.EndpointsConfig))[0])
		}
	}

	return UpdaterSpec{
		Name: UpdaterContainerName,
		Config: &container.Config{
			Image:       params.NewImageID,
			User:        self.Config.User,
			Env:         env,
			Cmd:         updaterArgs(params),
			Labels:      map[string]string{UpdaterLabel: params.RequestID},
			Healthcheck: &container.HealthConfig{Test: []string{"NONE"}},
		},
		HostConfig:       hostConfig,
		NetworkingConfig: networking,
		Credentials:      credentials,
	}
}

// credentialsArchive is the tar to copy to the root of the updater.
func credentialsArchive(content []byte) (*bytes.Buffer, error) {
	dir := strings.TrimPrefix(updaterConfigDir, "/")
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	if err := writer.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: dir + "/", Mode: 0o755}); err != nil {
		return nil, err
	}
	if err := writer.WriteHeader(&tar.Header{Name: dir + "/config.json", Mode: 0o600, Size: int64(len(content))}); err != nil {
		return nil, err
	}
	if _, err := writer.Write(content); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return &archive, nil
}

func isDockerSocket(point container.MountPoint) bool {
	return strings.HasSuffix(point.Destination, "docker.sock") || strings.HasSuffix(point.Source, "docker.sock")
}

// projectMounts mounts the Compose files read-only at their host paths, so
// relative paths in them resolve to the same host paths.
func projectMounts(project ComposeProject) []mount.Mount {
	dirs := []string{path.Clean(project.WorkingDir)}
	for _, file := range slices.Concat(project.ConfigFiles, project.EnvFiles) {
		dirs = append(dirs, path.Dir(file))
	}
	slices.Sort(dirs)

	var mounts []mount.Mount
	for _, dir := range slices.Compact(dirs) {
		mounts = append(mounts, mount.Mount{Type: mount.TypeBind, Source: dir, Target: dir, ReadOnly: true})
	}
	return mounts
}

func updaterArgs(p Params) []string {
	encoded, _ := json.Marshal(p)
	return []string{"self-update", "--params", string(encoded)}
}
