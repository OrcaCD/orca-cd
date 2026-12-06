import { createHmac, hkdfSync } from "node:crypto";
import { decodeJwt, SignJWT, UnsecuredJWT } from "jose";
import { ADMIN_EMAIL, ADMIN_NAME, APP_URL } from "../const.ts";

export const AUTH_COOKIE = "orcacd_auth";

// Must match APP_SECRET in docker-compose.e2e.yml
const APP_SECRET = "supersecretkey_minimum_32_characters";

function deriveSigningKey(secret: string) {
	return Buffer.from(hkdfSync("sha512", secret, Buffer.alloc(0), "JWT_HMAC_KEY", 64));
}

const hubKey = deriveSigningKey(APP_SECRET);

const base64url = (value: Buffer | string) => Buffer.from(value).toString("base64url");

export type Claims = Record<string, unknown>;

export interface TokenOptions {
	subject: string;
	/** Seconds relative to now, negative values produce an expired token */
	expiresIn?: number;
	role?: string;
	/** Defaults to the hub's APP_SECRET */
	secret?: string;
}

/** The claims of a valid user token, so tests can break one claim at a time */
export function userClaims({ subject, expiresIn = 3600, role = "admin" }: TokenOptions): Claims {
	const now = Math.floor(Date.now() / 1000);
	return {
		iss: APP_URL,
		sub: subject,
		aud: ["user"],
		iat: now - 7200,
		nbf: now - 7200,
		exp: now + expiresIn,
		name: ADMIN_NAME,
		email: ADMIN_EMAIL,
		role,
		isLocal: true,
	};
}

/** Signs a user token the same way the hub does */
export function signUserToken(options: TokenOptions) {
	return new SignJWT(userClaims(options))
		.setProtectedHeader({ alg: "HS512", typ: "JWT" })
		.sign(deriveSigningKey(options.secret ?? APP_SECRET));
}

/** Signs arbitrary claims with the hub's key and an arbitrary header */
export function forgeToken(claims: Claims, header: Claims = { alg: "HS512", typ: "JWT" }) {
	return forgeRawPayload(JSON.stringify(claims), header);
}

/** Signs a payload that does not have to be a JSON object with the hub's key */
export function forgeRawPayload(payload: string, header: Claims = { alg: "HS512", typ: "JWT" }) {
	const signingInput = `${base64url(JSON.stringify(header))}.${base64url(payload)}`;
	return `${signingInput}.${base64url(createHmac("sha512", hubKey).update(signingInput).digest())}`;
}

/** Algorithm downgrade: a correctly signed token that uses a weaker HMAC than the hub expects */
export function downgradedHmacToken(claims: Claims, alg: "HS256" | "HS384") {
	return new SignJWT(claims).setProtectedHeader({ alg, typ: "JWT" }).sign(hubKey);
}

/** Replaces claims of a token without re-signing it */
export function withClaims(token: string, changes: Claims) {
	const [header, , signature] = token.split(".");
	const payload = base64url(JSON.stringify({ ...decodeJwt(token), ...changes }));
	return `${header}.${payload}.${signature}`;
}

/** Keeps the claims of a token but drops the signature and claims alg "none" */
export function unsignedToken(token: string) {
	return new UnsecuredJWT(decodeJwt(token)).encode();
}
