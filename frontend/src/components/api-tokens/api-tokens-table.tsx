import { Trash2 } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { CardContent } from "@/components/ui/card";
import {
	Table,
	TableBody,
	TableCell,
	TableHead,
	TableHeader,
	TableRow,
} from "@/components/ui/table";
import { CardStackSkeleton } from "@/components/resources/collection-states";
import ErrorAlert from "@/components/alerts/error-alert";
import ConfirmationDialog from "@/components/dialogs/confirm-dialog";
import { InfoTooltip, InfoTooltipContent, InfoTooltipTrigger } from "@/components/info-tooltip";
import { RelativeTime } from "@/components/relative-time";
import { useNow } from "@/hooks/use-now";
import { allApiTokens, type ApiToken, apiTokenScopeLabel, ownApiTokens } from "@/lib/api-tokens";
import { useAuth } from "@/lib/auth";
import { m } from "@/lib/paraglide/messages";
import { useFetch } from "@/lib/api";
import { toast } from "@/components/ui/toast";
import { toastError } from "@/components/toast-error";

// The body of a card listing API tokens. The rows span the whole card and the
// outer cells line up with the card header.
export function ApiTokensTable({
	allUsers = false,
}: {
	/** Lists the tokens of all users, for admins, instead of the own ones. */
	allUsers?: boolean;
}) {
	const { path, revoke } = allUsers ? allApiTokens : ownApiTokens;
	const { data: tokens, error } = useFetch<ApiToken[]>(path);

	async function handleRevoke(id: string) {
		try {
			await revoke(id);
			toast.add({ type: "success", title: m.apiTokenRevoked() });
		} catch (err) {
			toastError(err, m.failedRevokeApiToken());
		}
	}

	if (!tokens?.length) {
		return (
			<CardContent>
				{tokens ? (
					<p className="py-6 text-center text-muted-foreground">{m.noApiTokens()}</p>
				) : error ? (
					<ErrorAlert title={m.apiTokensLoadFailed()} error={error} />
				) : (
					<CardStackSkeleton label={m.loadingApiTokens()} heights={["h-24"]} />
				)}
			</CardContent>
		);
	}

	return (
		<Table>
			<TableHeader>
				<TableRow>
					<TableHead className="pl-(--card-spacing)">{m.name()}</TableHead>
					{allUsers && <TableHead>{m.apiTokenOwner()}</TableHead>}
					<TableHead className="w-full">{m.apiTokenScopes()}</TableHead>
					<TableHead>{m.apiTokenExpires()}</TableHead>
					<TableHead>{m.apiTokenLastUsed()}</TableHead>
					<TableHead className="pr-(--card-spacing)">
						<span className="sr-only">{m.actions()}</span>
					</TableHead>
				</TableRow>
			</TableHeader>
			<TableBody>
				{tokens.map((token) => (
					<ApiTokenRow
						key={token.id}
						token={token}
						showOwner={allUsers}
						onRevoke={() => void handleRevoke(token.id)}
					/>
				))}
			</TableBody>
		</Table>
	);
}

function ApiTokenRow({
	token,
	showOwner,
	onRevoke,
}: {
	token: ApiToken;
	showOwner: boolean;
	onRevoke: () => void;
}) {
	const now = useNow();
	const isExpired = new Date(token.expiresAt).getTime() <= now;

	return (
		<TableRow>
			<TableCell className="pl-(--card-spacing)">
				<div className="flex items-center gap-2 font-medium">
					{token.name}
					{token.oauth && (
						<InfoTooltip>
							<InfoTooltipTrigger
								render={<Badge variant="secondary" className="cursor-help" />}
								nativeButton={false}
							>
								{m.apiTokenConnectedApp()}
							</InfoTooltipTrigger>
							<InfoTooltipContent>{m.apiTokenConnectedAppDescription()}</InfoTooltipContent>
						</InfoTooltip>
					)}
				</div>
				<code className="font-mono text-xs text-muted-foreground">{token.prefix}…</code>
			</TableCell>
			{showOwner && (
				<TableCell>
					<ApiTokenOwnerCell token={token} />
				</TableCell>
			)}
			<TableCell className="whitespace-normal">
				<div className="flex flex-wrap gap-1">
					{token.scopes.map((scope) => (
						<Badge key={scope} variant={scope === "admin" ? "default" : "outline"}>
							{apiTokenScopeLabel(scope)}
						</Badge>
					))}
				</div>
			</TableCell>
			<TableCell>
				{isExpired ? (
					<Badge variant="destructive">{m.apiTokenExpired()}</Badge>
				) : (
					<RelativeTime value={token.expiresAt} future />
				)}
			</TableCell>
			<TableCell>
				<RelativeTime value={token.lastUsedAt} fallback={m.never()} />
			</TableCell>
			<TableCell className="pr-(--card-spacing) text-right">
				<ConfirmationDialog
					onConfirm={onRevoke}
					title={m.revokeApiTokenConfirmTitle({ name: token.name })}
					description={m.revokeApiTokenConfirmDescription()}
					confirmText={m.revoke()}
					triggerText={
						<>
							<Trash2 className="h-4 w-4" />
							<span className="sr-only">{m.revoke()}</span>
						</>
					}
					triggerProps={{ variant: "ghost", size: "icon" }}
				/>
			</TableCell>
		</TableRow>
	);
}

function ApiTokenOwnerCell({ token }: { token: ApiToken }) {
	const { auth } = useAuth();
	if (!token.owner) {
		return <span className="text-muted-foreground">-</span>;
	}

	return (
		<>
			<div>
				{token.owner.name}
				{token.owner.id === auth.profile?.id && (
					<Badge variant="outline" className="ml-2">
						{m.you()}
					</Badge>
				)}
			</div>
			<span className="text-xs text-muted-foreground">{token.owner.email}</span>
		</>
	);
}
