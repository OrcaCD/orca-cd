import { ExternalLink } from "lucide-react";

export function DocsLink({ href, children }: { href: string; children: string }) {
	return (
		<a
			href={href}
			target="_blank"
			rel="noopener noreferrer"
			className="inline-flex w-fit items-center gap-1 text-xs font-medium text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
		>
			{children}
			<ExternalLink className="size-3" aria-hidden="true" />
		</a>
	);
}
