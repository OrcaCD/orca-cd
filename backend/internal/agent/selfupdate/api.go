package selfupdate

import (
	"context"

	"github.com/moby/moby/client"
)

type API interface {
	ContainerInspect(ctx context.Context, container string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error)
	ImageInspect(ctx context.Context, image string, opts ...client.ImageInspectOption) (client.ImageInspectResult, error)
}

var _ API = client.APIClient(nil)

type ComposeProject struct {
	Name        string
	Service     string
	WorkingDir  string
	ConfigFiles []string
	EnvFiles    []string
}
