import { fetcher, useFetch } from "./api";

export interface AuthProviderInfo {
	id: string;
	name: string;
}

export interface OIDCProviderDetail {
	id: string;
	name: string;
	issuerUrl: string;
	clientId: string;
	scopes: string;
	enabled: boolean;
	requireVerifiedEmail: boolean;
	autoSignup: boolean;
	groupsClaim: string;
	callbackUrl: string;
	createdAt: string;
	updatedAt: string;
}

interface OIDCProviderRequest {
	name: string;
	issuerUrl: string;
	clientId: string;
	/** Left out to keep the current one. */
	clientSecret?: string;
	scopes: string;
	enabled: boolean;
	requireVerifiedEmail: boolean;
	autoSignup: boolean;
	groupsClaim: string;
}

export function createOIDCProvider(data: OIDCProviderRequest): Promise<OIDCProviderDetail> {
	return fetcher<OIDCProviderDetail>(`/admin/oidc-providers`, "POST", data);
}

export function updateOIDCProvider(
	id: string,
	data: OIDCProviderRequest,
): Promise<OIDCProviderDetail> {
	return fetcher<OIDCProviderDetail>(`/admin/oidc-providers/${id}`, "PUT", data);
}

export async function deleteOIDCProvider(id: string): Promise<void> {
	await fetcher(`/admin/oidc-providers/${id}`, "DELETE");
}

export function useOIDCProviders() {
	return useFetch<OIDCProviderDetail[]>("/admin/oidc-providers");
}
