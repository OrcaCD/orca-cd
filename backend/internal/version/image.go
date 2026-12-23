package version

import (
	"strings"

	"golang.org/x/mod/semver"
)

const agentImageRepository = "ghcr.io/orcacd/agent"

// AgentImage returns the agent image that matches this hub build.
func AgentImage() string {
	return agentImageRepository + ":" + agentImageTag(Version)
}

func ReleaseImageTag(release string) (string, bool) {
	if _, ok := mainBuildTime(release); ok {
		return release, true
	}
	v, ok := normalize(release)
	if !ok {
		return "", false
	}
	return strings.TrimPrefix(v, "v"), true
}

func ImageTagTracksRelease(tag, release string) bool {
	if _, ok := mainBuildTime(release); ok {
		return tag == "main"
	}
	if tag == "latest" {
		return true
	}
	v, ok := normalize(release)
	if !ok {
		return false
	}
	if strings.HasPrefix(tag, "v") || strings.Count(tag, ".") > 1 {
		return false
	}
	if !semver.IsValid("v" + tag) {
		return false
	}
	if strings.Contains(tag, ".") {
		return semver.MajorMinor(v) == semver.MajorMinor("v"+tag)
	}
	return semver.Major(v) == semver.Major("v"+tag)
}

func agentImageTag(hubVersion string) string {
	// Builds from main are published under the "main" tag.
	if _, ok := mainBuildTime(hubVersion); ok || hubVersion == untimedMainBuild {
		return "main"
	}
	// Release images are tagged without the "v" prefix.
	if v, ok := normalize(hubVersion); ok {
		return strings.TrimPrefix(v, "v")
	}
	return "latest"
}
