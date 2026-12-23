package version

import (
	"strings"

	"golang.org/x/mod/semver"
)

type AgentUpdateManualReason string

const (
	AgentUpdatePinned        AgentUpdateManualReason = "pinned"
	AgentUpdateTagNotCovered AgentUpdateManualReason = "tag_not_covered"
	AgentUpdateUnsupported   AgentUpdateManualReason = "unsupported"
	AgentUpdateNotCompose    AgentUpdateManualReason = "not_compose"
	AgentUpdateDisabled      AgentUpdateManualReason = "disabled"
	AgentUpdateAgentTooOld   AgentUpdateManualReason = "agent_too_old"
)

type AgentUpdateOffer struct {
	AvailableVersion string
	ManualReason     AgentUpdateManualReason
}

func EvaluateAgentUpdate(hubVersion, agentVersion, imageRef, blocker string, selfUpdateCapable bool) AgentUpdateOffer {
	if !isPublishedBuild(hubVersion) || !IsNewerRelease(agentVersion, hubVersion) {
		return AgentUpdateOffer{}
	}
	capable := selfUpdateCapable && agentVersion != untimedMainBuild
	return AgentUpdateOffer{
		AvailableVersion: hubVersion,
		ManualReason:     agentUpdateManualReason(hubVersion, imageRef, blocker, capable),
	}
}

func agentUpdateManualReason(hubVersion, imageRef, blocker string, selfUpdateCapable bool) AgentUpdateManualReason {
	if !selfUpdateCapable {
		return AgentUpdateAgentTooOld
	}
	switch blocker {
	case "":
	case "disabled":
		return AgentUpdateDisabled
	case "not_compose":
		return AgentUpdateNotCompose
	default:
		return AgentUpdateUnsupported
	}
	if imageRef == "" {
		return AgentUpdateUnsupported
	}

	_, tag, digest := SplitImageRef(imageRef)
	if digest != "" {
		return AgentUpdatePinned
	}
	if tag == "" {
		tag = "latest"
	}
	if strings.Count(tag, ".") >= 2 && semver.IsValid("v"+tag) {
		return AgentUpdatePinned
	}
	release, _ := ReleaseImageTag(hubVersion)
	if !ImageTagTracksRelease(tag, release) {
		return AgentUpdateTagNotCovered
	}
	return ""
}

func SameRelease(a, b string) bool {
	if _, ok := mainBuildTime(a); ok {
		return a == b
	}
	na, ok := normalize(a)
	if !ok {
		return false
	}
	nb, ok := normalize(b)
	return ok && na == nb
}

func isPublishedBuild(v string) bool {
	if _, ok := mainBuildTime(v); ok {
		return true
	}
	if _, ok := normalize(v); !ok {
		return false
	}
	return gitDescribeSuffix.ReplaceAllString(v, "") == v
}

func SplitImageRef(ref string) (repository, tag, digest string) {
	ref, digest, _ = strings.Cut(ref, "@")
	// A colon before the last slash is a port.
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		return ref[:i], ref[i+1:], digest
	}
	return ref, "", digest
}
