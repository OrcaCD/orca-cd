import type { ReactNode } from "react";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";

export function SummaryCard({
	icon,
	label,
	children,
}: {
	icon: ReactNode;
	label: string;
	children: ReactNode;
}) {
	return (
		<Card className="gap-2 bg-card">
			<CardHeader>
				<CardTitle className="flex items-center gap-2 text-sm font-normal text-muted-foreground">
					{icon}
					{label}
				</CardTitle>
			</CardHeader>
			<CardContent className="min-w-0">{children}</CardContent>
		</Card>
	);
}
