export const maxAdditionalFiles = 64;

const reserved = new Set([
	"compose.yaml",
	"compose.override.yaml",
	"compose.override.yml",
	"docker-compose.override.yaml",
	"docker-compose.override.yml",
	".env",
]);

export function isComposeFile(path: string): boolean {
	return path.endsWith(".yml") || path.endsWith(".yaml");
}

/** Directory of a file with a trailing slash, or an empty string at the root of the repository. */
export function directoryOf(path: string): string {
	return path.slice(0, path.lastIndexOf("/") + 1);
}

/** Path of a file next to the deployed compose file, or null if it can't be deployed with it. */
export function additionalFileDestination(
	composePath: string,
	repositoryPath: string,
): string | null {
	if (!composePath || repositoryPath === composePath || repositoryPath.trim() !== repositoryPath) {
		return null;
	}
	const directory = directoryOf(composePath);
	if (!repositoryPath.startsWith(directory)) {
		return null;
	}
	const destination = repositoryPath.slice(directory.length);
	const segments = destination.split("/");
	if (
		reserved.has(segments[0].toLowerCase()) ||
		segments.some((segment) => !segment || segment === "." || segment === "..") ||
		destination.includes("\\") ||
		destination.includes(":")
	) {
		return null;
	}
	return destination;
}
