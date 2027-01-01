import { createFileRoute, redirect, Link } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import { Fingerprint } from "lucide-react";
import { z } from "zod";
import { useEffect, useEffectEvent, useRef, useState } from "react";
import { useAuth } from "@/lib/auth";
import type { AuthProviderInfo } from "@/lib/oidc";
import { API_BASE, fetcher } from "@/lib/api";
import {
	hasLastLogin,
	PASSKEY_LOGIN,
	renewLoginRedirect,
	setPendingLogin,
	takeLastLogin,
	takeLoginRedirect,
} from "@/lib/login";
import { getSetupStatus } from "@/lib/setup";
import { m } from "@/lib/paraglide/messages";
import { AuthErrorBanner, AuthLayout, authControlClass } from "@/components/auth/auth-layout";
import { cn } from "@/lib/utils";
import {
	isPasskeyCancelled,
	loginWithPasskey,
	passkeyErrorMessage,
	passkeysSupported,
} from "@/lib/passkeys";

const loginSearchSchema = z.object({
	error: z.string().optional(),
});

function getOidcErrorMessages(): Record<string, string> {
	return {
		access_denied: m.oidcErrorAccessDenied(),
		invalid_callback: m.oidcErrorInvalidCallback(),
		missing_state: m.oidcErrorMissingState(),
		provider_not_found: m.oidcErrorProviderNotFound(),
		authentication_failed: m.oidcErrorAuthenticationFailed(),
		email_not_verified: m.oidcErrorEmailNotVerified(),
		signup_disabled: m.oidcErrorSignupDisabled(),
		internal_error: m.oidcErrorInternalError(),
		account_creation_failed: m.oidcErrorAccountCreationFailed(),
		account_linking_failed: m.oidcErrorAccountLinkingFailed(),
		account_update_failed: m.oidcErrorAccountUpdateFailed(),
		provider_email_conflict: m.oidcErrorProviderEmailConflict(),
		token_generation_failed: m.oidcErrorTokenGenerationFailed(),
		role_sync_failed: m.oidcErrorRoleSyncFailed(),
	};
}

function getLoginErrorMessage(error?: string): string | null {
	if (!error) {
		return null;
	}

	if (!Object.keys(getOidcErrorMessages()).includes(error)) {
		return m.oidcErrorAuthenticationFailed();
	}

	return getOidcErrorMessages()[error];
}

function authorizeUrl(provider: AuthProviderInfo): string {
	return `${API_BASE}/auth/oidc/${provider.id}/authorize`;
}

export const Route = createFileRoute("/login")({
	validateSearch: (search) => loginSearchSchema.parse(search),
	beforeLoad: ({ context }) => {
		if (context.auth.isAuthenticated) {
			throw redirect({ to: "/" });
		}
	},
	loader: async () => {
		const { needsSetup, providers, localAuthEnabled, demo } = await getSetupStatus();
		if (needsSetup) {
			throw redirect({ to: "/register" });
		}

		return { providers, localAuthEnabled, demo };
	},
	component: LoginComponent,
	head: () => ({
		meta: [
			{
				title: m.login(),
			},
		],
	}),
});

function LoginComponent() {
	const { providers, localAuthEnabled, demo } = Route.useLoaderData();
	const { error } = Route.useSearch();
	const loginErrorMessage = getLoginErrorMessage(error);

	return (
		<AuthLayout>
			<LoginForm
				providers={providers}
				localAuthEnabled={localAuthEnabled}
				demo={demo}
				loginErrorMessage={loginErrorMessage}
			/>
		</AuthLayout>
	);
}

function LoginForm({
	providers,
	localAuthEnabled,
	demo,
	loginErrorMessage,
}: {
	providers: AuthProviderInfo[];
	localAuthEnabled: boolean;
	demo: boolean;
	loginErrorMessage: string | null;
}) {
	const { auth, refreshAuth, checkSessionExpired } = useAuth();
	const [isLoading, setIsLoading] = useState(false);
	const [submitError, setSubmitError] = useState<string | null>(null);
	const supported = passkeysSupported();
	const hasProviders = providers.length > 0;

	const manualLoginStarted = useRef(false);

	useEffect(() => {
		// Another tab may have logged in as well
		if (auth.isAuthenticated) {
			renewLoginRedirect();
			// Loading the page drops everything that was cached for the last user
			window.location.replace(takeLoginRedirect() ?? "/");
		}
	}, [auth.isAuthenticated]);

	function rememberProviderLogin(provider: AuthProviderInfo) {
		renewLoginRedirect();
		setPendingLogin(provider.id);
	}

	const loginAutomatically = useEffectEvent(async () => {
		if (loginErrorMessage || !auth.sessionEnded || !hasLastLogin()) {
			return;
		}
		// The hub is asked again, as another tab may have logged in while this one
		// waited for the focus
		if (!(await checkSessionExpired()) || manualLoginStarted.current) {
			return;
		}
		const method = takeLastLogin();
		if (method === PASSKEY_LOGIN) {
			if (localAuthEnabled && supported) {
				await login({ automatic: true });
			}
			return;
		}
		const provider = providers.find(({ id }) => id === method);
		if (provider) {
			rememberProviderLogin(provider);
			window.location.assign(authorizeUrl(provider));
		}
	});

	useEffect(() => {
		if (loginErrorMessage) {
			setPendingLogin(null);
		}
	}, [loginErrorMessage]);

	useEffect(() => {
		// Browsers reject passkey requests of a page without focus, and nobody is
		// there to answer them
		if (document.hasFocus()) {
			void loginAutomatically();
			return;
		}
		const onFocus = () => void loginAutomatically();
		window.addEventListener("focus", onFocus, { once: true });
		return () => window.removeEventListener("focus", onFocus);
	}, []);

	async function login({ automatic = false } = {}) {
		manualLoginStarted.current ||= !automatic;
		setIsLoading(true);
		setSubmitError(null);
		try {
			if (demo) {
				await fetcher("/auth/demo", "POST");
			} else {
				await loginWithPasskey();
			}
			await refreshAuth();
		} catch (error) {
			// Some browsers only allow passkey requests after a click
			if (!automatic || !isPasskeyCancelled(error)) {
				setSubmitError(passkeyErrorMessage(error));
			}
		} finally {
			setIsLoading(false);
		}
	}

	return (
		<div className="flex flex-col gap-6">
			<div className="flex flex-col gap-2">
				<h1 className="text-3xl font-semibold tracking-tight sm:text-4xl">
					{m.loginToYourAccount()}
				</h1>
				<p className="text-sm text-balance text-muted-foreground">
					{demo ? m.demoLoginDescription() : m.passkeyLoginDescription()}
				</p>
			</div>
			{loginErrorMessage && <AuthErrorBanner message={loginErrorMessage} />}
			{(localAuthEnabled || demo) && (
				<div className="flex flex-col gap-3">
					<Button
						className={cn(authControlClass, "w-full")}
						disabled={isLoading || (!demo && !supported)}
						onClick={() => login()}
					>
						<Fingerprint data-icon="inline-start" />
						{isLoading ? m.loggingIn() : demo ? m.exploreDemo() : m.signInWithPasskey()}
					</Button>
					{!demo && !supported && <AuthErrorBanner message={m.passkeysUnsupported()} />}
					{!demo && (
						<Link className="text-center text-sm underline underline-offset-4" to="/register">
							{m.setUpPasskey()}
						</Link>
					)}
				</div>
			)}
			{submitError && <AuthErrorBanner message={submitError} />}
			{hasProviders && localAuthEnabled && (
				<div className="flex items-center gap-4">
					<Separator className="flex-1" />
					<span className="text-muted-foreground text-xs">{m.or()}</span>
					<Separator className="flex-1" />
				</div>
			)}
			{hasProviders && (
				<div className="flex flex-col gap-2">
					{providers.map((provider) => (
						<Button
							key={provider.id}
							variant="outline"
							className={cn(authControlClass, "w-full")}
							nativeButton={false}
							render={
								<a
									href={authorizeUrl(provider)}
									onClick={() => {
										manualLoginStarted.current = true;
										rememberProviderLogin(provider);
									}}
								>
									{m.continueWith({ providerName: provider.name })}
								</a>
							}
						/>
					))}
				</div>
			)}
			{!localAuthEnabled && !hasProviders && !demo && (
				<p className="text-center text-sm text-muted-foreground">{m.noLoginMethodsAvailable()}</p>
			)}
		</div>
	);
}
