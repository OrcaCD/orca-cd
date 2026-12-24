import { createFileRoute } from "@tanstack/react-router";
import { Card, CardAction, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ApiTokensTable } from "@/components/api-tokens/api-tokens-table";
import CreateApiTokenDialog from "@/components/api-tokens/create-api-token-dialog";
import { usePermissions } from "@/lib/permissions";
import { m } from "@/lib/paraglide/messages";

export const Route = createFileRoute("/_authenticated/settings/api-tokens")({
	component: ApiTokensSettingsPage,
	head: () => ({
		meta: [
			{
				title: m.settingsApiTokensHeadTitle(),
			},
		],
	}),
});

function ApiTokensSettingsPage() {
	const { can } = usePermissions();
	return (
		<Card>
			<CardHeader className="flex flex-col gap-3 sm:grid">
				<CardTitle>{m.apiTokens()}</CardTitle>
				<CardDescription>
					{m.apiTokensDescription()}
					{!can("api_token", "create") && <> {m.apiTokensCreateNotAllowed()}</>}
				</CardDescription>
				{can("api_token", "create") && (
					<CardAction>
						<CreateApiTokenDialog />
					</CardAction>
				)}
			</CardHeader>
			<ApiTokensTable />
		</Card>
	);
}
