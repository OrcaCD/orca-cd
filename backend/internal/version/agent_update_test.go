package version

import "testing"

func TestEvaluateAgentUpdate(t *testing.T) {
	const repo = "ghcr.io/orcacd/agent"

	tests := []struct {
		name      string
		hub       string
		agent     string
		imageRef  string
		blocker   string
		capable   bool
		available string
		manual    AgentUpdateManualReason
	}{
		{name: "latest tag", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":latest", capable: true, available: "v0.10.0"},
		{name: "no tag means latest", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo, capable: true, available: "v0.10.0"},
		{name: "major tag that contains the hub version", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":0", capable: true, available: "v0.10.0"},
		{name: "minor tag that contains the hub version", hub: "v0.10.2", agent: "v0.10.0", imageRef: repo + ":0.10", capable: true, available: "v0.10.2"},
		{name: "registry with a port", hub: "v0.10.0", agent: "v0.9.0", imageRef: "registry.local:5000/orcacd/agent:latest", capable: true, available: "v0.10.0"},

		{name: "full version tag is pinned", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":0.9.0", capable: true, available: "v0.10.0", manual: AgentUpdatePinned},
		{name: "digest is pinned", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + "@sha256:abc", capable: true, available: "v0.10.0", manual: AgentUpdatePinned},
		{name: "tag tracking digest is pinned", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":latest@sha256:abc", capable: true, available: "v0.10.0", manual: AgentUpdatePinned},
		{name: "minor tag that excludes the hub version", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":0.9", capable: true, available: "v0.10.0", manual: AgentUpdateTagNotCovered},
		{name: "major tag that excludes the hub version", hub: "v1.0.0", agent: "v0.9.0", imageRef: repo + ":0", capable: true, available: "v1.0.0", manual: AgentUpdateTagNotCovered},
		{name: "other tag", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":stable", capable: true, available: "v0.10.0", manual: AgentUpdateTagNotCovered},

		{name: "not in a container", hub: "v0.10.0", agent: "v0.9.0", blocker: "not_in_container", capable: true, available: "v0.10.0", manual: AgentUpdateUnsupported},
		{name: "local image", hub: "v0.10.0", agent: "v0.9.0", imageRef: "agent:dev", blocker: "local_image", capable: true, available: "v0.10.0", manual: AgentUpdateUnsupported},
		{name: "orchestrated", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":latest", blocker: "orchestrated", capable: true, available: "v0.10.0", manual: AgentUpdateUnsupported},
		{name: "auto remove", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":latest", blocker: "auto_remove", capable: true, available: "v0.10.0", manual: AgentUpdateUnsupported},
		{name: "not started with compose", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":latest", blocker: "not_compose", capable: true, available: "v0.10.0", manual: AgentUpdateNotCompose},
		{name: "disabled on the host", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":latest", blocker: "disabled", capable: true, available: "v0.10.0", manual: AgentUpdateDisabled},
		{name: "a blocker wins over the tag", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":0.9.0", blocker: "not_compose", capable: true, available: "v0.10.0", manual: AgentUpdateNotCompose},
		{name: "unknown blocker is unsupported", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":latest", blocker: "something_new", capable: true, available: "v0.10.0", manual: AgentUpdateUnsupported},
		{name: "no image ref and no blocker", hub: "v0.10.0", agent: "v0.9.0", capable: true, available: "v0.10.0", manual: AgentUpdateUnsupported},
		{name: "agent without the capability", hub: "v0.10.0", agent: "v0.9.0", imageRef: repo + ":latest", capable: false, available: "v0.10.0", manual: AgentUpdateAgentTooOld},

		{name: "agent is up to date", hub: "v0.10.0", agent: "v0.10.0", imageRef: repo + ":latest", capable: true},
		{name: "agent is newer", hub: "v0.10.0", agent: "v0.11.0", imageRef: repo + ":latest", capable: true},
		{name: "agent without a version", hub: "v0.10.0", imageRef: repo + ":latest", capable: true},
		{name: "agent is a dev build", hub: "v0.10.0", agent: "dev", imageRef: repo + ":latest", capable: true},
		{name: "hub is a dev build", hub: "dev", agent: "v0.9.0", imageRef: repo + ":latest", capable: true},
		{name: "hub is the main build", hub: "main", agent: "v0.9.0", imageRef: repo + ":latest", capable: true},
		{name: "hub is a build after a release", hub: "v0.10.0-3-gabc1234", agent: "v0.9.0", imageRef: repo + ":latest", capable: true},
		{name: "hub is a dirty build", hub: "v0.10.0-dirty", agent: "v0.9.0", imageRef: repo + ":latest", capable: true},
		{name: "hub without the v prefix", hub: "0.10.0", agent: "0.9.0", imageRef: repo + ":latest", capable: true, available: "0.10.0"},
		{name: "release candidate hub", hub: "v0.10.0-rc.1", agent: "v0.9.0", imageRef: repo + ":latest", capable: true, available: "v0.10.0-rc.1"},

		{name: "older main build", hub: "main-200", agent: "main-100", imageRef: repo + ":main", capable: true, available: "main-200"},
		{name: "main build from before timestamps", hub: "main-200", agent: "main", imageRef: repo + ":main", capable: true, available: "main-200", manual: AgentUpdateAgentTooOld},
		{name: "same main build", hub: "main-200", agent: "main-200", imageRef: repo + ":main", capable: true},
		{name: "newer main build", hub: "main-200", agent: "main-300", imageRef: repo + ":main", capable: true},
		{name: "main build with a release tag", hub: "main-200", agent: "main-100", imageRef: repo + ":latest", capable: true, available: "main-200", manual: AgentUpdateTagNotCovered},
		{name: "release hub and main agent", hub: "v0.10.0", agent: "main-100", imageRef: repo + ":main", capable: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := EvaluateAgentUpdate(tt.hub, tt.agent, tt.imageRef, tt.blocker, tt.capable)
			if got.AvailableVersion != tt.available {
				t.Errorf("available version = %q, want %q", got.AvailableVersion, tt.available)
			}
			if got.ManualReason != tt.manual {
				t.Errorf("manual reason = %q, want %q", got.ManualReason, tt.manual)
			}
		})
	}
}

func TestSameRelease(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"v0.10.0", "v0.10.0", true},
		{"v0.10.0", "0.10.0", true},
		{"v0.10.0", "v0.10.1", false},
		{"v0.10.0-rc.1", "v0.10.0", false},
		{"dev", "dev", false},
		{"", "", false},
		{"v0.10.0", "", false},
		{"main-100", "main-100", true},
		{"main-100", "main-200", false},
		{"main", "main", false},
	}
	for _, tt := range tests {
		if got := SameRelease(tt.a, tt.b); got != tt.want {
			t.Errorf("SameRelease(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}
