package selfupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

const resultLogLines = 200

func (m *Manager) Resume(ctx context.Context) {
	id, requestID, found, err := m.findUpdater(ctx)
	switch {
	case err != nil:
		m.cfg.Log.Debug().Err(err).Msg("could not look for an update in progress, trying again in the background")
		go func() {
			select {
			case <-time.After(m.cfg.RetryInterval):
				m.Resume(ctx)
			case <-ctx.Done():
			}
		}()
	case found:
		m.cfg.Gate.Lock()
		go m.finish(ctx, id, requestID)
	}
}

func (m *Manager) findUpdater(ctx context.Context) (id, requestID string, found bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, preflightTimeout)
	defer cancel()
	list, err := m.cfg.API.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("label", UpdaterLabel)})
	if err != nil {
		return "", "", false, err
	}
	if len(list.Items) == 0 {
		return "", "", false, nil
	}
	return list.Items[0].ID, list.Items[0].Labels[UpdaterLabel], true, nil
}

func (m *Manager) finish(ctx context.Context, updaterID, requestID string) {
	defer m.cfg.Gate.Unlock()

	res := m.waitForResult(ctx, updaterID, requestID)
	if ctx.Err() != nil {
		return
	}
	m.cfg.Log.Info().Str("request_id", res.RequestID).Str("outcome", string(res.Outcome)).Str("error", res.Error).Msg("agent update ended")
	m.deliver(ctx, resultStatus(res))

	cleanup := context.WithoutCancel(ctx)
	if _, err := m.cfg.API.ContainerRemove(cleanup, updaterID, client.ContainerRemoveOptions{Force: true}); err != nil && !cerrdefs.IsNotFound(err) {
		m.cfg.Log.Warn().Err(err).Msg("could not remove the updater container")
	}
	if res.Outcome == OutcomeSucceeded && res.OldImageID != "" {
		if _, err := m.cfg.API.ImageRemove(cleanup, res.OldImageID, client.ImageRemoveOptions{}); err != nil {
			m.cfg.Log.Debug().Err(err).Msg("did not remove the image of the old agent")
		}
	}
}

func (m *Manager) waitForResult(ctx context.Context, updaterID, requestID string) Result {
	fail := func(format string, args ...any) Result {
		return Result{RequestID: requestID, Outcome: OutcomeFailed, Error: fmt.Sprintf(format, args...)}
	}

	deadline := time.Now().Add(updaterLimit)
	for {
		result, err := m.cfg.API.ContainerInspect(ctx, updaterID, client.ContainerInspectOptions{})
		switch {
		case ctx.Err() != nil:
			return Result{}
		case cerrdefs.IsNotFound(err):
			return fail("the updater container disappeared")
		case err != nil:
			m.cfg.Log.Debug().Err(err).Msg("could not inspect the updater container")
		case result.Container.State != nil && !result.Container.State.Running && !result.Container.State.Restarting:
			logs := readLogs(ctx, m.cfg.API, updaterID, resultLogLines)
			if res, ok := parseResult(logs); ok {
				if res.RequestID == "" {
					res.RequestID = requestID
				}
				return res
			}
			res := fail("the updater exited with exit code %d without a result", result.Container.State.ExitCode)
			res.Log = tail(logs, logTailLines)
			return res
		}

		if time.Now().After(deadline) {
			return fail("the updater did not finish within %s", updaterLimit)
		}
		select {
		case <-time.After(m.cfg.PollInterval):
		case <-ctx.Done():
			return Result{}
		}
	}
}

func resultStatus(res Result) *messages.AgentUpdateStatus {
	phase := messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED
	switch res.Outcome {
	case OutcomeSucceeded:
		phase = messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_COMPLETED
	case OutcomeRolledBack:
		phase = messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_ROLLED_BACK
	}
	return &messages.AgentUpdateStatus{
		RequestId:    res.RequestID,
		Phase:        phase,
		ErrorMessage: res.Error,
		LogTail:      res.Log,
	}
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func parseResult(log string) (Result, bool) {
	lines := strings.Split(strings.TrimSpace(log), "\n")
	for _, line := range slices.Backward(lines) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var result Result
		if err := json.Unmarshal([]byte(line), &result); err != nil || result.Outcome == "" {
			return Result{}, false
		}
		return result, true
	}
	return Result{}, false
}
