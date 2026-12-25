// Package applicationenv holds the rules for changing the environment variables
// of an application, which the REST API and the MCP tools share.
package applicationenv

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/envrules"
	"github.com/OrcaCD/orca-cd/internal/version"
)

// UpdateTimeout is how long the agent may take for an update and its redeploy.
const UpdateTimeout = envrules.LockWaitTimeout + envrules.WriteTimeout + envrules.RedeployTimeout + 30*time.Second

const (
	maxPathBytes = 4096
	maxFiles     = 100
)

// CheckAgent reports whether an agent of the given version can manage
// environment variables.
func CheckAgent(agentVersion string) error {
	if agentVersion == "" || version.CheckAgentCompatibility(version.Version, agentVersion) == version.AgentIncompatible {
		return fmt.Errorf("this agent is too old to manage environment variables, please update it to version %s or newer", strings.TrimSuffix(version.MinAgentVersion, "-0"))
	}
	return nil
}

// Validate checks changes before they are sent to an agent. Its errors never
// contain a value, as it can be a secret.
func Validate(files []*messages.EnvFileChanges) error {
	if len(files) == 0 {
		return errors.New("no changes")
	}
	if len(files) > maxFiles {
		return fmt.Errorf("at most %d env files can be changed at once", maxFiles)
	}

	seenPaths := make(map[string]struct{}, len(files))
	for _, file := range files {
		if file.Path == "" || len(file.Path) > maxPathBytes || !utf8.ValidString(file.Path) || strings.ContainsRune(file.Path, 0) {
			return errors.New("invalid env file path")
		}
		if _, dup := seenPaths[file.Path]; dup {
			return fmt.Errorf("env file %q is listed more than once", file.Path)
		}
		seenPaths[file.Path] = struct{}{}

		if file.ExpectedRevision == "" {
			return fmt.Errorf("env file %q: expectedRevision is required", file.Path)
		}
		if err := validateChanges(file.Changes); err != nil {
			return fmt.Errorf("env file %q: %w", file.Path, err)
		}
	}
	return nil
}

func validateChanges(changes []*messages.EnvChange) error {
	if len(changes) == 0 {
		return errors.New("no changes")
	}
	if len(changes) > envrules.MaxKeysPerFile {
		return fmt.Errorf("at most %d changes per file", envrules.MaxKeysPerFile)
	}

	seenKeys := make(map[string]struct{}, len(changes))
	for _, change := range changes {
		if !utf8.ValidString(change.Key) {
			return errors.New("key is not valid UTF-8")
		}
		if err := envrules.ValidateKey(change.Key); err != nil {
			return fmt.Errorf("key %q %w", change.Key, err)
		}
		if _, dup := seenKeys[change.Key]; dup {
			return fmt.Errorf("key %q is listed more than once", change.Key)
		}
		seenKeys[change.Key] = struct{}{}

		if change.Delete {
			continue
		}
		if err := envrules.ValidateValue(change.Value); err != nil {
			return fmt.Errorf("value of key %q %w", change.Key, err)
		}
	}
	return nil
}
