import {
	browserSupportsWebAuthn,
	startAuthentication,
	startRegistration,
	WebAuthnError,
	type PublicKeyCredentialCreationOptionsJSON,
	type PublicKeyCredentialRequestOptionsJSON,
} from "@simplewebauthn/browser";
import { fetcher } from "./api";
import { m } from "@/lib/paraglide/messages";
import { errorMessage } from "@/lib/utils";

export interface Passkey {
	id: string;
	name: string;
	createdAt: string;
	lastUsedAt: string | null;
}

export function passkeysSupported(): boolean {
	return window.isSecureContext && browserSupportsWebAuthn();
}

export function passkeyErrorMessage(error: unknown): string {
	if (error instanceof WebAuthnError) {
		if (error.code === "ERROR_AUTHENTICATOR_PREVIOUSLY_REGISTERED") {
			return m.passkeyAlreadyRegistered();
		}
		if (error.name === "NotAllowedError" || error.name === "AbortError") {
			return m.passkeyCancelled();
		}
	}
	return errorMessage(error, m.passkeyFailed());
}

function requireSupport() {
	if (!passkeysSupported()) {
		throw new Error(m.passkeysUnsupported());
	}
}

export async function loginWithPasskey(): Promise<void> {
	requireSupport();
	const optionsJSON = await fetcher<PublicKeyCredentialRequestOptionsJSON>(
		"/auth/passkeys/login/begin",
		"POST",
	);
	const response = await startAuthentication({ optionsJSON });
	await fetcher("/auth/passkeys/login/finish", "POST", response);
}

/** The first user registers with the setup code, the others with a code an admin gave them. */
export async function registerPasskey(
	data: { name: string; email: string; setupCode: string } | { enrollmentToken: string },
): Promise<void> {
	requireSupport();
	const optionsJSON = await fetcher<PublicKeyCredentialCreationOptionsJSON>(
		"/auth/passkeys/register/begin",
		"POST",
		data,
	);
	const response = await startRegistration({ optionsJSON });
	await fetcher("/auth/passkeys/register/finish", "POST", response);
}

export async function addPasskey(name: string): Promise<void> {
	const verificationToken = await verifyPasskey("add");
	const optionsJSON = await fetcher<PublicKeyCredentialCreationOptionsJSON>(
		"/auth/passkeys/begin",
		"POST",
		{ name, verificationToken },
	);
	const response = await startRegistration({ optionsJSON });
	await fetcher("/auth/passkeys/finish", "POST", response);
}

export async function deletePasskey(id: string): Promise<void> {
	const verificationToken = await verifyPasskey("delete", id);
	await fetcher(`/auth/passkeys/${id}`, "DELETE", { verificationToken });
}

async function verifyPasskey(action: "add" | "delete", passkeyId?: string): Promise<string> {
	requireSupport();
	const optionsJSON = await fetcher<PublicKeyCredentialRequestOptionsJSON>(
		"/auth/passkeys/verify/begin",
		"POST",
		{ action, passkeyId },
	);
	const response = await startAuthentication({ optionsJSON });
	const result = await fetcher<{ verificationToken: string }>(
		"/auth/passkeys/verify/finish",
		"POST",
		response,
	);
	return result.verificationToken;
}
