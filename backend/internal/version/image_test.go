package version

import "testing"

func TestAgentImageTag(t *testing.T) {
	tests := []struct {
		name string
		hub  string
		want string
	}{
		{"release", "v0.9.2", "0.9.2"},
		{"release without v prefix", "0.9.2", "0.9.2"},
		{"pre-release", "v0.10.0-rc.1", "0.10.0-rc.1"},
		{"git describe build", "v0.9.2-3-gabc123-dirty", "0.9.2"},
		{"main build", "main", "main"},
		{"timestamped main build", "main-100", "main"},
		{"dev build", "dev", "latest"},
		{"empty", "", "latest"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := agentImageTag(tt.hub); got != tt.want {
				t.Errorf("agentImageTag(%q) = %q, want %q", tt.hub, got, tt.want)
			}
		})
	}
}

func TestAgentImage(t *testing.T) {
	original := Version
	t.Cleanup(func() { Version = original })

	Version = "v1.2.3"
	if got, want := AgentImage(), "ghcr.io/orcacd/agent:1.2.3"; got != want {
		t.Errorf("AgentImage() = %q, want %q", got, want)
	}
}

func TestImageTagTracksRelease(t *testing.T) {
	tests := []struct {
		name    string
		tag     string
		release string
		want    bool
	}{
		{"latest", "latest", "v1.4.0", true},
		{"major covers release", "1", "1.4.0", true},
		{"minor covers release", "1.4", "v1.4.2", true},
		{"major excludes release", "1", "2.0.0", false},
		{"minor excludes release", "1.4", "1.5.0", false},
		{"pinned tag", "1.4.0", "1.4.0", false},
		{"pre-release tag", "1.4.0-rc.1", "1.4.0-rc.1", false},
		{"main", "main", "1.4.0", false},
		{"empty tag", "", "1.4.0", false},
		{"v prefixed tag", "v1", "1.4.0", false},
		{"pre-release release", "1", "1.4.0-rc.1", true},
		{"invalid release", "1", "dev", false},
		{"latest with invalid release", "latest", "dev", true},
		{"main covers a main build", "main", "main-100", true},
		{"latest excludes a main build", "latest", "main-100", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ImageTagTracksRelease(tt.tag, tt.release); got != tt.want {
				t.Errorf("ImageTagTracksRelease(%q, %q) = %v, want %v", tt.tag, tt.release, got, tt.want)
			}
		})
	}
}

func TestReleaseImageTag(t *testing.T) {
	tests := []struct {
		release string
		want    string
		ok      bool
	}{
		{"v1.4.0", "1.4.0", true},
		{"1.4.0", "1.4.0", true},
		{"1.4.0-rc.1", "1.4.0-rc.1", true},
		{"dev", "", false},
		{"main", "", false},
		{"main-100", "main-100", true},
		{"", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.release, func(t *testing.T) {
			got, ok := ReleaseImageTag(tt.release)
			if got != tt.want || ok != tt.ok {
				t.Errorf("ReleaseImageTag(%q) = %q, %v, want %q, %v", tt.release, got, ok, tt.want, tt.ok)
			}
		})
	}
}
