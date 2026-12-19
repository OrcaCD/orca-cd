import type { MockUser, ProfileSource, Tamper, AuthRequest } from "../../mock/oidc/store.ts";
import { mockControl } from "./mock-control.ts";
import { expect, type Page } from "@playwright/test";
import { OIDC_MOCK_ISSUER, OIDC_MOCK_CONTROL_URL } from "../const.ts";

export { OIDC_MOCK_ISSUER };

export const OIDC_MOCK_AVATAR_URL = `${OIDC_MOCK_ISSUER}/e2e/avatar.svg`;
export const OIDC_MOCK_NOT_AN_IMAGE_URL = `${OIDC_MOCK_ISSUER}/e2e/not-an-image`;
export const OIDC_MOCK_MISSING_IMAGE_URL = `${OIDC_MOCK_ISSUER}/e2e/missing.png`;

export type { MockUser, ProfileSource };

const control = mockControl("OIDC", `${OIDC_MOCK_CONTROL_URL}/__control`);

export async function setMockUser(sub: string, user: MockUser) {
	await control(`users/${sub}`, "PUT", user);
}

export async function registerMockClient(
	clientId: string,
	secret: string,
	redirectUris: string[],
	profileSource: ProfileSource = "id_token",
) {
	await control(`clients/${clientId}`, "PUT", { secret, redirectUris, profileSource });
}

/** Changes the state or the path of the redirect to the hub that ends a login with the client */
export async function tamperCallback(clientId: string, tamper: Tamper) {
	await control(`clients/${clientId}/tamper`, "PUT", tamper);
}

export async function authorizationRequests(clientId: string) {
	return (await (await control(`clients/${clientId}/requests`, "GET")).json()) as AuthRequest[];
}

export async function signInAtMock(page: Page, sub: string) {
	await expect(page.getByRole("heading", { name: "Mock Identity Provider" })).toBeVisible();
	await page.getByRole("button", { name: `Sign in as ${sub}`, exact: true }).click();
}

export async function denyAtMock(page: Page) {
	await expect(page.getByRole("heading", { name: "Mock Identity Provider" })).toBeVisible();
	await page.getByRole("button", { name: "Deny access" }).click();
}
