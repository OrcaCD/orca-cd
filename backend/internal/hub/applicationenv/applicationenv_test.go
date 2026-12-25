package applicationenv

import (
	"strings"
	"testing"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/version"
)

func TestCheckAgent(t *testing.T) {
	previous := version.Version
	version.Version = "v0.7.0"
	t.Cleanup(func() { version.Version = previous })

	for agentVersion, wantErr := range map[string]bool{"": true, "v0.0.1": true, "v0.7.0": false} {
		if err := CheckAgent(agentVersion); (err != nil) != wantErr {
			t.Errorf("CheckAgent(%q) = %v, want an error: %v", agentVersion, err, wantErr)
		}
	}
}

func TestValidate(t *testing.T) {
	file := func(changes ...*messages.EnvChange) *messages.EnvFileChanges {
		return &messages.EnvFileChanges{Path: ".env", ExpectedRevision: "rev", Changes: changes}
	}
	set := func(key, value string) *messages.EnvChange { return &messages.EnvChange{Key: key, Value: value} }

	tests := []struct {
		name  string
		files []*messages.EnvFileChanges
		want  string
	}{
		{"valid", []*messages.EnvFileChanges{file(set("A", "1"), &messages.EnvChange{Key: "B", Delete: true})}, ""},
		{"no files", nil, "no changes"},
		{"too many files", make([]*messages.EnvFileChanges, maxFiles+1), "at most 100 env files"},
		{"no revision", []*messages.EnvFileChanges{{Path: ".env", Changes: []*messages.EnvChange{set("A", "1")}}}, "expectedRevision is required"},
		{"duplicate file", []*messages.EnvFileChanges{file(set("A", "1")), file(set("B", "1"))}, "listed more than once"},
		{"no changes in the file", []*messages.EnvFileChanges{file()}, "no changes"},
		{"duplicate key", []*messages.EnvFileChanges{file(set("A", "1"), set("A", "2"))}, `key "A" is listed more than once`},
		{"invalid key", []*messages.EnvFileChanges{file(set("A=B", "1"))}, `key "A=B" may only contain`},
		{"invalid value", []*messages.EnvFileChanges{file(set("A", "hunter2\x00"))}, `value of key "A" contains control characters`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(tt.files)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() error = %v, want it to contain %q", err, tt.want)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("the error contains the value: %v", err)
			}
		})
	}
}
