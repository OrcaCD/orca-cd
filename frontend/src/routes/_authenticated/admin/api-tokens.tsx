import { createFileRoute } from "@tanstack/react-router";
import { Card, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ApiTokensTable } from "@/components/api-tokens/api-tokens-table";
import { m } from "@/lib/paraglide/messages";

export const Route = createFileRoute("/_authenticated/admin/api-tokens")({
	component: AdminApiTokensPage,
	head: () => ({
		meta: [
			{
				title: `${m.admin()} - ${m.apiTokens()}`,
			},
		],
	}),
});

function AdminApiTokensPage() {
	return (
		<Card>
			<CardHeader>
				<CardTitle>{m.apiTokens()}</CardTitle>
				<CardDescription>{m.adminApiTokensDescription()}</CardDescription>
			</CardHeader>
			<ApiTokensTable allUsers />
		</Card>
	);
}
