import type { ReactNode } from "react";

export function Mono({ children }: { children: ReactNode }) {
	return (
		<code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs break-all">{children}</code>
	);
}
