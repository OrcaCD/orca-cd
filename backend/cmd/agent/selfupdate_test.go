package main

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/agent/selfupdate"
)

func testParams() selfupdate.Params {
	return selfupdate.Params{
		RequestID: "req-1",
		Compose: selfupdate.ComposeProject{
			Name:        "orca",
			Service:     "agent",
			WorkingDir:  "/srv/orca",
			ConfigFiles: []string{"/srv/orca/compose.yaml", "/srv/orca/compose.override.yaml"},
			EnvFiles:    []string{"/srv/orca/agent.env"},
		},
		ImageRef:   "ghcr.io/orcacd/agent:latest",
		OldImageID: "sha256:old",
		NewImageID: "sha256:new",
	}
}

func TestSelfUpdateCommand_PassesTheParams(t *testing.T) {
	want := testParams()
	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}

	var got selfupdate.Params
	cmd := newSelfUpdateCmd(func(_ context.Context, params selfupdate.Params) int {
		got = params
		return 0
	})
	cmd.SetArgs([]string{"--params", string(encoded)})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("params = %+v, want %+v", got, want)
	}
}

func TestSelfUpdateCommand_RejectsMissingParams(t *testing.T) {
	incomplete := testParams()
	incomplete.Compose.ConfigFiles = nil
	encoded, _ := json.Marshal(incomplete)

	for name, args := range map[string][]string{
		"no flag":    {},
		"not json":   {"--params", "request-id=req-1"},
		"incomplete": {"--params", string(encoded)},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := newSelfUpdateCmd(func(context.Context, selfupdate.Params) int {
				t.Error("the update ran without its parameters")
				return 0
			})
			cmd.SetArgs(args)
			cmd.SilenceErrors = true
			cmd.SilenceUsage = true

			if err := cmd.Execute(); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestSelfUpdateCommand_IsHidden(t *testing.T) {
	if !newSelfUpdateCmd(nil).Hidden {
		t.Error("the command is internal and must not be listed")
	}
}
