import { createFileRoute, redirect } from "@tanstack/react-router";
import { PlugZap } from "lucide-react";
import { useState } from "react";
import { AuthErrorBanner, AuthLayout, authControlClass } from "@/components/auth/auth-layout";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
	Field,
	FieldContent,
	FieldDescription,
	FieldLabel,
	FieldLegend,
	FieldSet,
	FieldTitle,
} from "@/components/ui/field";
import { Skeleton } from "@/components/ui/skeleton";
import { useFetch } from "@/lib/api";
import { apiTokenScopeLabel, type ApiTokenScope } from "@/lib/api-tokens";
import { useAuth, useLeaveOnSessionEnd } from "@/lib/auth";
import { rememberLoginRedirect } from "@/lib/login";
import {
	answerOAuthAuthorizationRequest,
	oauthAuthorizeQuery,
	consentPageUrl,
	oauthErrorRedirect,
	parseOAuthRedirect,
	type OAuthAuthorizationRequest,
} from "@/lib/oauth";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";

// The consent page of the hub's OAuth server, where the user lets an MCP
// client like Claude Code use OrcaCD.
export const Route = createFileRoute("/oauth/authorize")({
	beforeLoad: ({ context }) => {
		if (!context.auth.isAuthenticated) {
			rememberLoginRedirect(consentPageUrl());
			throw redirect({ to: "/login" });
		}
	},
	component: OAuthAuthorizePage,
	head: () => ({
		meta: [
			{
				title: m.oauthAuthorizeHeadTitle(),
			},
		],
	}),
});

// The hub checked the redirect when the client registered. This only keeps a
// page that runs code from being opened, should that check ever miss one.
function leaveTo(url: string) {
	const protocol = parseOAuthRedirect(url)?.protocol;
	if (!protocol || ["javascript:", "data:", "vbscript:"].includes(protocol)) {
		return;
	}
	window.location.assign(url);
}

function OAuthAuthorizePage() {
	useLeaveOnSessionEnd();
	const query = oauthAuthorizeQuery();
	const { data, error } = useFetch<OAuthAuthorizationRequest>(`/oauth/authorize?${query}`, {
		revalidateOnFocus: false,
		revalidateOnReconnect: false,
		shouldRetryOnError: false,
	});
	const redirect = data ? parseOAuthRedirect(data.redirectUri) : null;
	return (
		<AuthLayout>
			{error || (data && !redirect) ? (
				<div className="flex flex-col gap-4">
					<h1 className="text-3xl font-semibold tracking-tight">{m.oauthAuthorizeFailed()}</h1>
					<AuthErrorBanner
						message={
							error instanceof Error
								? error.message
								: error
									? m.oauthAuthorizeFailed()
									: m.oauthInvalidRedirect()
						}
					/>
					<BackToAppButton redirectUrl={error ? oauthErrorRedirect(error) : null} />
				</div>
			) : data && redirect ? (
				<ConsentForm query={query} request={data} redirect={redirect} />
			) : (
				<div className="flex flex-col gap-4" aria-busy="true">
					<Skeleton className="h-10 w-3/4" />
					<Skeleton className="h-24 w-full" />
					<Skeleton className="h-40 w-full" />
				</div>
			)}
		</AuthLayout>
	);
}

function ConsentForm({
	query,
	request,
	redirect,
}: {
	query: string;
	request: OAuthAuthorizationRequest;
	redirect: URL;
}) {
	const { auth } = useAuth();
	const [scopes, setScopes] = useState<ApiTokenScope[]>(() =>
		request.scopes.filter(({ grantable }) => grantable).map(({ scope }) => scope),
	);
	const [submitting, setSubmitting] = useState<"approve" | "deny" | null>(null);
	const [answered, setAnswered] = useState<"approve" | "deny" | null>(null);
	const [submitError, setSubmitError] = useState<string | null>(null);
	const [errorRedirect, setErrorRedirect] = useState<string | null>(null);

	async function answer(approve: boolean) {
		setSubmitting(approve ? "approve" : "deny");
		setSubmitError(null);
		setErrorRedirect(null);
		try {
			const url = await answerOAuthAuthorizationRequest(query, approve, approve ? scopes : []);
			setAnswered(approve ? "approve" : "deny");
			leaveTo(url);
		} catch (err) {
			setSubmitError(err instanceof Error ? err.message : m.oauthAuthorizeFailed());
			setErrorRedirect(oauthErrorRedirect(err));
		} finally {
			setSubmitting(null);
		}
	}

	if (answered) {
		return (
			<div className="flex flex-col gap-2">
				<h1 className="text-3xl font-semibold tracking-tight">
					{m.oauthReturningTo({ clientName: request.clientName })}
				</h1>
				<p className="text-sm text-muted-foreground">
					{answered === "approve" ? m.oauthReturningDescription() : m.oauthDeniedDescription()}
				</p>
			</div>
		);
	}

	return (
		<div className="flex flex-col gap-6">
			<div className="flex flex-col gap-2">
				<PlugZap className="size-8 text-muted-foreground" aria-hidden="true" />
				<h1 className="text-3xl font-semibold tracking-tight text-balance">
					{m.oauthAuthorizeTitle({ clientName: request.clientName })}
				</h1>
				<p className="text-sm text-muted-foreground">
					{m.oauthAuthorizeDescription({
						name: auth.profile?.name ?? "",
						email: auth.profile?.email ?? "",
					})}
				</p>
			</div>

			<div className="flex flex-col gap-1 rounded-md border bg-muted/40 px-3 py-2 text-sm">
				{request.clientHost && (
					<div>
						<span className="text-muted-foreground">{m.oauthClientPublishedBy()} </span>
						<code className="font-mono break-all">{request.clientHost}</code>
					</div>
				)}
				<div>
					<span className="text-muted-foreground">{m.oauthRedirectsTo()} </span>
					<code className="font-mono break-all">{`${redirect.protocol}//${redirect.host}`}</code>
				</div>
			</div>

			<p className="text-sm text-muted-foreground">{consentWarning(request, redirect)}</p>

			{!request.canAuthorize && <AuthErrorBanner message={m.apiTokensCreateNotAllowed()} />}

			<FieldSet>
				<FieldLegend variant="label">{m.oauthRequestedScopes()}</FieldLegend>
				<div className="flex flex-col gap-2">
					{request.scopes.map(({ scope, grantable }) => {
						const id = `oauth-scope-${scope}`;
						return (
							<FieldLabel key={scope} htmlFor={id}>
								<Field orientation="horizontal" data-disabled={!grantable || !request.canAuthorize}>
									<Checkbox
										id={id}
										checked={scopes.includes(scope)}
										disabled={!grantable || !request.canAuthorize}
										onCheckedChange={(checked) =>
											setScopes((current) =>
												checked ? [...current, scope] : current.filter((s) => s !== scope),
											)
										}
									/>
									<FieldContent>
										<FieldTitle>{apiTokenScopeLabel(scope)}</FieldTitle>
										{!grantable && <FieldDescription>{m.oauthScopeNotAllowed()}</FieldDescription>}
									</FieldContent>
								</Field>
							</FieldLabel>
						);
					})}
				</div>
			</FieldSet>

			<p className="text-sm text-muted-foreground">{m.oauthRevokeHint()}</p>

			{submitError && <AuthErrorBanner message={submitError} />}
			<BackToAppButton redirectUrl={errorRedirect} />

			<div className="flex flex-col gap-2 sm:flex-row">
				<Button
					className={cn(authControlClass, "sm:flex-1")}
					disabled={submitting !== null || !request.canAuthorize || scopes.length === 0}
					onClick={() => answer(true)}
				>
					{submitting === "approve" ? m.oauthAllowing() : m.oauthAllow()}
				</Button>
				<Button
					variant="outline"
					className={cn(authControlClass, "sm:flex-1")}
					disabled={submitting !== null}
					onClick={() => answer(false)}
				>
					{m.oauthDeny()}
				</Button>
			</div>
		</div>
	);
}

// What the user should check before allowing the app. A published name only
// says which app it is when the answer goes to that app's own site: on this
// computer, any program can receive it.
function consentWarning(request: OAuthAuthorizationRequest, redirect: URL): string {
	if (!request.clientHost) {
		return m.oauthAuthorizeWarning();
	}
	// The hub only allows http on loopback addresses, and other schemes open
	// an app on this computer.
	return redirect.protocol === "https:"
		? m.oauthAuthorizeWarningPublished({ host: request.clientHost })
		: m.oauthAuthorizeWarningLocal({ clientName: request.clientName, host: request.clientHost });
}

// Sends the user back to the app after an error. It takes a click, as anyone
// can register an app, so a link to the consent page must not redirect to it
// on its own (RFC 9700 section 4.11.2).
function BackToAppButton({ redirectUrl }: { redirectUrl: string | null }) {
	const url = redirectUrl ? parseOAuthRedirect(redirectUrl) : null;
	if (!redirectUrl || !url) {
		return null;
	}
	return (
		<Button
			variant="outline"
			className={cn(authControlClass, "w-full")}
			onClick={() => leaveTo(redirectUrl)}
		>
			{m.oauthBackToApp({ host: `${url.protocol}//${url.host}` })}
		</Button>
	);
}
