import type { RepositoryProvider } from "@/lib/repositories";
import { cn } from "@/lib/utils";

export function GitProviderIcon({
	provider,
	alt,
	className,
}: {
	provider: RepositoryProvider;
	alt: string;
	className: string;
}) {
	const file = provider === "generic" ? "git" : provider;
	return (
		<img
			src={`/assets/icons/repositories/${file}.svg`}
			alt={alt}
			className={cn(className, provider === "github" && "dark:invert")}
		/>
	);
}
