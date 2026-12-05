package composewarnings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

const (
	CodeInvalidCompose            = "invalid_compose"
	CodeUnsupportedComposeFeature = "unsupported_compose_feature"
	CodeMissingRestartPolicy      = "missing_restart_policy"
	CodeDatabaseWithoutVolume     = "database_without_volume"
	CodePrivilegedContainer       = "privileged_container"
	CodeHostNetwork               = "host_network"
	CodeHostNamespace             = "host_namespace"
)

type Warning struct {
	Code    string `json:"code"`
	Service string `json:"service,omitempty"`
	Field   string `json:"field,omitempty"`
}

func IsKnownCode(code string) bool {
	switch code {
	case CodeInvalidCompose,
		CodeUnsupportedComposeFeature,
		CodeMissingRestartPolicy,
		CodeDatabaseWithoutVolume,
		CodePrivilegedContainer,
		CodeHostNetwork,
		CodeHostNamespace:
		return true
	default:
		return false
	}
}

// FilterKnown drops retired or unrecognized warning codes so old database rows
// and older agents cannot surface removed warnings.
func FilterKnown(warnings []Warning) []Warning {
	filtered := make([]Warning, 0, len(warnings))
	for _, warning := range warnings {
		if IsKnownCode(warning.Code) {
			filtered = append(filtered, warning)
		}
	}
	return filtered
}

func Decode(raw string) ([]Warning, error) {
	var warnings []Warning
	if err := json.Unmarshal([]byte(raw), &warnings); err != nil {
		return []Warning{}, err
	}
	return FilterKnown(warnings), nil
}

func Hash(composeFile string) string {
	sum := sha256.Sum256([]byte(composeFile))
	return hex.EncodeToString(sum[:])
}
