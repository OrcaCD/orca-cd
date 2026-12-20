package selfupdate

import (
	"bytes"
	"context"
	"io"
	"strconv"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

const maxLogBytes = 256 << 10 // 256 KiB

func readLogs(ctx context.Context, api API, id string, lines int) string {
	stream, err := api.ContainerLogs(ctx, id, client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Tail:       strconv.Itoa(lines),
	})
	if err != nil {
		return ""
	}
	defer func() { _ = stream.Close() }()

	raw, err := io.ReadAll(io.LimitReader(stream, maxLogBytes))
	if err != nil && len(raw) == 0 {
		return ""
	}
	var out bytes.Buffer
	if _, err := stdcopy.StdCopy(&out, &out, bytes.NewReader(raw)); err != nil {
		// Not multiplexed, e.g. the container has a TTY.
		return string(raw)
	}
	return out.String()
}
