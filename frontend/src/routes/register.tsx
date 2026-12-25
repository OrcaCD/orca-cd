import { TextField } from "@/components/form-fields";
import { createFileRoute, redirect, useNavigate, Link } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import { Field, FieldGroup } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { z } from "zod";
import { useForm, useStore } from "@tanstack/react-form";
import { toast } from "@/components/ui/toast";
import { useEffect, useRef, useState } from "react";
import { useAuth } from "@/lib/auth";
import { fetcher } from "@/lib/api";
import { getSetupStatus } from "@/lib/setup";
import { m } from "@/lib/paraglide/messages";
import { cn, errorMessage } from "@/lib/utils";
import { AuthErrorBanner, AuthLayout, authControlClass } from "@/components/auth/auth-layout";
import { registerPasskey, passkeyErrorMessage, passkeysSupported } from "@/lib/passkeys";
import { userProfileSchema } from "@/components/users/user-schema";

export const Route = createFileRoute("/register")({
	beforeLoad: ({ context }) => {
		if (context.auth.isAuthenticated) {
			throw redirect({ to: "/" });
		}
	},
	loader: async () => {
		const { needsSetup, localAuthEnabled, demo } = await getSetupStatus();
		if (demo || (!needsSetup && !localAuthEnabled)) {
			throw redirect({ to: "/login" });
		}
		return { needsSetup };
	},
	component: RegisterComponent,
	head: () => ({
		meta: [
			{
				title: m.createYourAccount(),
			},
		],
	}),
});

function RegisterComponent() {
	const { needsSetup } = Route.useLoaderData();
	const [setupCode, setSetupCode] = useState<string | null>(null);

	return (
		<AuthLayout>
			{!needsSetup ? (
				<EnrollmentForm />
			) : setupCode === null ? (
				<SetupCodeForm onVerified={setSetupCode} />
			) : (
				<RegisterAccountForm setupCode={setupCode} />
			)}
		</AuthLayout>
	);
}

/** Reads a code from a link like `/register#setup-code=…`. */
function linkedCode(param: "setup-code" | "enrollment-code"): string {
	return new URLSearchParams(window.location.hash.slice(1)).get(param)?.trim() ?? "";
}

/** The code is a secret, so it does not stay in the address bar. */
function removeLinkedCode() {
	history.replaceState(null, "", window.location.pathname + window.location.search);
}

async function verifyLinkedSetupCode(): Promise<string | null> {
	const setupCode = linkedCode("setup-code");
	if (!setupCode) {
		return null;
	}

	removeLinkedCode();
	await fetcher("/auth/setup/verify", "POST", { setupCode });
	return setupCode;
}

function SetupCodeForm({ onVerified }: { onVerified: (setupCode: string) => void }) {
	const [isLoading, setIsLoading] = useState(true);
	const [submitError, setSubmitError] = useState<string | null>(null);
	const checkedSetupLink = useRef(false);

	const setupCodeSchema = z.object({
		setupCode: z.string().trim().min(1, m.validationSetupCodeRequired()),
	});

	const form = useForm({
		defaultValues: { setupCode: "" },
		validators: { onSubmit: setupCodeSchema },
		onSubmit: async ({ value }) => {
			setIsLoading(true);
			setSubmitError(null);
			const setupCode = value.setupCode.trim();
			try {
				await fetcher("/auth/setup/verify", "POST", { setupCode });
				onVerified(setupCode);
			} catch (err) {
				setSubmitError(errorMessage(err, m.toastSetupCodeVerificationFailed()));
			} finally {
				setIsLoading(false);
			}
		},
	});

	// The hub logs a link with the code in the fragment, which is never sent to a server
	useEffect(() => {
		// Strict Mode reruns this effect after the first run has cleared the fragment.
		if (checkedSetupLink.current) {
			return;
		}
		checkedSetupLink.current = true;

		const verifyLinkedCode = async () => {
			try {
				const setupCode = await verifyLinkedSetupCode();
				if (setupCode !== null) {
					onVerified(setupCode);
				}
			} catch (err) {
				setSubmitError(errorMessage(err, m.toastSetupCodeVerificationFailed()));
			} finally {
				setIsLoading(false);
			}
		};
		void verifyLinkedCode();
	}, [onVerified]);

	return (
		<div className="flex flex-col gap-6">
			<div className="flex flex-col gap-2">
				<h1 className="text-3xl font-semibold tracking-tight">{m.enterSetupCode()}</h1>
				<p className="text-sm text-balance text-muted-foreground">
					{m.enterSetupCodeDescription()}
				</p>
			</div>

			<form
				onSubmit={async (e) => {
					e.preventDefault();
					await form.handleSubmit();
				}}
			>
				<FieldGroup>
					<form.Field name="setupCode">
						{(field) => (
							<TextField
								field={field}
								label={m.setupCode()}
								placeholder="XXXX-XXXX-XXXX-XXXX"
								className={cn(authControlClass, "font-mono uppercase")}
								required
								autoComplete="off"
								autoCapitalize="characters"
								spellCheck={false}
								autoFocus
							/>
						)}
					</form.Field>
					<Field>
						<Button type="submit" className={cn(authControlClass, "w-full")} disabled={isLoading}>
							{isLoading ? m.verifyingSetupCode() : m.next()}
						</Button>
					</Field>
				</FieldGroup>
			</form>
			{submitError && <AuthErrorBanner message={submitError} />}
		</div>
	);
}

function RegisterAccountForm({ setupCode }: { setupCode: string }) {
	const navigate = useNavigate();
	const { refreshAuth } = useAuth();
	const [submitError, setSubmitError] = useState<string | null>(null);

	const form = useForm({
		defaultValues: { name: "", email: "" },
		validators: { onSubmit: userProfileSchema },
		onSubmit: async ({ value }) => {
			setSubmitError(null);
			try {
				await registerPasskey({ ...value, setupCode });
				await refreshAuth();
				toast.add({ type: "success", title: m.toastAccountCreated() });
				await navigate({ to: "/" });
			} catch (err) {
				setSubmitError(passkeyErrorMessage(err));
			}
		},
	});
	const isLoading = useStore(form.store, (state) => state.isSubmitting);

	return (
		<div className="flex flex-col gap-6">
			<div className="flex flex-col gap-2">
				<h1 className="text-3xl font-semibold tracking-tight">{m.createYourAccount()}</h1>
				<p className="text-sm text-balance text-muted-foreground">
					{m.createPasskeyAccountDescription()}
				</p>
			</div>

			<form
				onSubmit={async (e) => {
					e.preventDefault();
					await form.handleSubmit();
				}}
			>
				<FieldGroup>
					<form.Field name="name">
						{(field) => (
							<TextField
								field={field}
								label={m.name()}
								className={authControlClass}
								placeholder={m.adminNamePlaceholder()}
								required
								autoComplete="name"
								autoFocus
							/>
						)}
					</form.Field>
					<form.Field name="email">
						{(field) => (
							<TextField
								field={field}
								label={m.email()}
								className={authControlClass}
								type="email"
								placeholder={m.emailPlaceholder()}
								required
								autoComplete="email"
							/>
						)}
					</form.Field>
					<Field>
						<Button
							type="submit"
							className={cn(authControlClass, "w-full")}
							disabled={isLoading || !passkeysSupported()}
						>
							{isLoading ? m.creatingAccount() : m.createPasskey()}
						</Button>
					</Field>
				</FieldGroup>
			</form>
			{!passkeysSupported() && <AuthErrorBanner message={m.passkeysUnsupported()} />}
			{submitError && <AuthErrorBanner message={submitError} />}
		</div>
	);
}

function EnrollmentForm() {
	const navigate = useNavigate();
	const { refreshAuth } = useAuth();
	const [code, setCode] = useState(() => linkedCode("enrollment-code"));
	const [isLoading, setIsLoading] = useState(false);
	const [error, setError] = useState<string | null>(null);
	useEffect(() => {
		if (linkedCode("enrollment-code")) {
			removeLinkedCode();
		}
	}, []);
	async function enroll(event: React.FormEvent<HTMLFormElement>) {
		event.preventDefault();
		setIsLoading(true);
		setError(null);
		try {
			await registerPasskey({ enrollmentToken: code.trim() });
			await refreshAuth();
			await navigate({ to: "/" });
		} catch (err) {
			setError(passkeyErrorMessage(err));
		} finally {
			setIsLoading(false);
		}
	}
	return (
		<div className="flex flex-col gap-6">
			<div className="flex flex-col gap-2">
				<h1 className="text-3xl font-semibold tracking-tight">{m.setUpPasskey()}</h1>
				<p className="text-sm text-muted-foreground">{m.enrollmentDescription()}</p>
			</div>
			<form onSubmit={enroll}>
				<FieldGroup>
					<Field>
						<Label htmlFor="enrollment-code">{m.enrollmentCode()}</Label>
						<Input
							id="enrollment-code"
							value={code}
							onChange={(event) => setCode(event.target.value)}
							required
							maxLength={128}
							autoComplete="off"
							spellCheck={false}
							autoFocus
						/>
					</Field>
					<Field>
						<Button type="submit" disabled={isLoading || !passkeysSupported()} className="w-full">
							{isLoading ? m.creatingAccount() : m.createPasskey()}
						</Button>
					</Field>
				</FieldGroup>
			</form>
			{!passkeysSupported() && <AuthErrorBanner message={m.passkeysUnsupported()} />}
			{error && <AuthErrorBanner message={error} />}
			<Link to="/login" className="text-center text-sm underline underline-offset-4">
				{m.backToLogin()}
			</Link>
		</div>
	);
}
