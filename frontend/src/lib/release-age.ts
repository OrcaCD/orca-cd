import { fetcher, useFetch } from "@/lib/api";
import type { Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { getLocale } from "@/lib/paraglide/runtime";

const hourInSeconds = 60 * 60;
const dayInSeconds = 24 * hourInSeconds;
export const maxReleaseAgeSeconds = 365 * dayInSeconds;

export type ReleaseAgeUnit = "hours" | "days";

export const unitSeconds: Record<ReleaseAgeUnit, number> = {
	hours: hourInSeconds,
	days: dayInSeconds,
};

// Whole days are shown as days, anything else as hours.
export function unitFor(seconds: number): ReleaseAgeUnit {
	return seconds % dayInSeconds === 0 ? "days" : "hours";
}

/** Rounded only to hide floating point noise, so it still shows the age that is saved. */
export function amountIn(seconds: number, unit: ReleaseAgeUnit): number {
	return Number((seconds / unitSeconds[unit]).toFixed(4));
}

export interface GlobalReleaseAgeSettings {
	minimumSeconds: number;
	allowedRegistries: string[];
}

export enum ImageUpdateStatus {
	UpToDate = "up_to_date",
	Waiting = "waiting",
	Blocked = "blocked",
	Updated = "updated",
	Failed = "failed",
	// A new image found by a check that doesn't pull, which the next image pull updates to.
	Available = "available",
	// The automatic image updates of the service are off. The other fields still show its last check.
	Disabled = "disabled",
}

// Where the minimum age of a service comes from, from strongest to weakest.
type ReleaseAgeSource = "service" | "application" | "global";

export interface ImageUpdate {
	service: string;
	image: string;
	status: ImageUpdateStatus;
	currentDigest: string;
	currentVersion: string;
	newDigest: string;
	newVersion: string;
	pushedAt: string | null;
	// firstSeen means pushedAt is when the agent first saw the image, as the registry has no push time.
	firstSeen: boolean;
	eligibleAt: string | null;
	minimumAgeSeconds: number;
	ageSource: ReleaseAgeSource;
	// The global minimum raised the age of its source.
	minimumAgeEnforced: boolean;
	reason: string;
}

export interface ImageUpdates {
	checkedAt: string | null;
	// No check succeeded yet, so the hub asked the agent for one.
	checkRequested: boolean;
	// Why the last check failed, empty after a success.
	checkError: string;
	images: ImageUpdate[];
}

export function updateGlobalReleaseAgeSettings(
	data: GlobalReleaseAgeSettings,
): Promise<GlobalReleaseAgeSettings> {
	return fetcher<GlobalReleaseAgeSettings>("/admin/settings/release-age", "PUT", data);
}

// Without service overrides.
export function effectiveMinimumSeconds(
	application: Application,
	global: GlobalReleaseAgeSettings,
): number {
	return Math.max(application.releaseAge.minimumSeconds ?? 0, global.minimumSeconds);
}

export function usesGlobalMinimum(
	application: Application,
	global: GlobalReleaseAgeSettings,
): boolean {
	const own = application.releaseAge.minimumSeconds;
	return own === null || own < global.minimumSeconds;
}

/** Like "3 days" or "12 hours". */
export function formatReleaseAge(seconds: number): string {
	if (seconds <= 0) {
		return m.releaseAgeOff();
	}
	const [value, unit] =
		seconds % dayInSeconds === 0
			? [seconds / dayInSeconds, "day"]
			: seconds % hourInSeconds === 0
				? [seconds / hourInSeconds, "hour"]
				: [Math.round(seconds / 60), "minute"];
	return new Intl.NumberFormat(getLocale(), {
		style: "unit",
		unit,
		unitDisplay: "long",
	}).format(value);
}

// shortDigest shortens "sha256:abc…" to its first 12 hex characters, like docker does.
function shortDigest(digest: string): string {
	return digest.replace(/^sha256:/, "").slice(0, 12);
}

// imageTag returns the tag of an image reference like "ghcr.io/org/app:1.2", which
// docker defaults to "latest". A reference pinned by digest alone has none.
function imageTag(image: string): string {
	const [name, digest] = image.split("@");
	const lastPart = name.slice(name.lastIndexOf("/") + 1);
	const colon = lastPart.indexOf(":");
	if (colon !== -1) {
		return lastPart.slice(colon + 1);
	}
	return digest ? "" : "latest";
}

// imageVersionLabel names the version of an image. Many images have no version
// label, so they fall back to their tag and short digest, which tells two
// versions of a tag like "latest" apart.
export function imageVersionLabel(image: string, version: string, digest: string): string {
	if (version) {
		return version;
	}
	const tag = imageTag(image);
	const short = shortDigest(digest);
	if (!short) {
		return tag || "–";
	}
	return tag ? `${tag} (${short})` : short;
}

export function useGlobalReleaseAge() {
	return useFetch<GlobalReleaseAgeSettings>("/settings/release-age");
}
