import { useRouter } from "@tanstack/react-router";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef } from "react";
import useSWR from "swr";
import { API_BASE, ApiError, fetcher, PROFILE_URL, setUnauthorizedHandler } from "./api";
import { confirmPendingLogin, forgetLogin } from "./login";
import { connect, disconnect } from "./sse";
import type { PermissionAction, PermissionResource, UserRole } from "./roles";

const AUTH_BROADCAST_CHANNEL = "orca-auth";

export interface AuthState {
	isAuthenticated: boolean;
	// The hub rejected the session, as opposed to the user signing out
	sessionEnded: boolean;
	isLoading: boolean;
	isAdmin: boolean;
	profile: Profile | null;
}

interface AuthContextValue {
	auth: AuthState;
	logout: () => Promise<void>;
	logoutEverywhere: () => Promise<void>;
	refreshAuth: () => Promise<void>;
	// Asks the hub whether the last session ran its full lifetime. Revoked and
	// missing sessions are not expired.
	checkSessionExpired: () => Promise<boolean>;
}

interface ResourceGrant {
	// Actions allowed on every resource of the type
	all: PermissionAction[];
	// Actions allowed on single resources, by resource ID
	resources: Record<string, PermissionAction[]>;
}

export interface Profile {
	id: string;
	name: string;
	email: string;
	picture?: string;
	isAdmin: boolean;
	roles: UserRole[];
	permissions: Record<PermissionResource, ResourceGrant>;
	isLocal: boolean;
	demo?: boolean;
}

// Stored in place of the profile, so a later request that fails doesn't bring the
// old profile back.
interface SignedOut {
	signedOut: "by-user" | "by-hub" | "expired";
}

const SIGNED_OUT_BY_USER: SignedOut = { signedOut: "by-user" };

async function loadSession(url: string): Promise<Profile | SignedOut> {
	try {
		return await fetcher<Profile>(url);
	} catch (error) {
		if (error instanceof ApiError && error.status === 401) {
			return { signedOut: error.body.reason === "session_expired" ? "expired" : "by-hub" };
		}
		throw error;
	}
}

const AuthContext = createContext<AuthContextValue | undefined>(undefined);

export function AuthProvider({ children }: { children: React.ReactNode }) {
	const {
		data: session,
		isLoading,
		mutate,
	} = useSWR<Profile | SignedOut>(PROFILE_URL, loadSession, {
		shouldRetryOnError: false,
	});

	const signedOut = session && "signedOut" in session ? session.signedOut : null;
	const data = session && "signedOut" in session ? undefined : session;
	const sessionEnded = signedOut !== null && signedOut !== "by-user";

	const isDemo = data?.demo ?? false;

	const auth: AuthState = useMemo(
		() => ({
			isLoading,
			profile: data || null,
			isAuthenticated: !!data,
			sessionEnded,
			isAdmin: data?.isAdmin ?? false,
		}),
		[isLoading, data, sessionEnded],
	);

	const refreshAuth = useCallback(async () => {
		await mutate();
	}, [mutate]);

	useEffect(() => {
		if (isLoading) {
			return;
		}
		// The demo hub has no event stream
		if (auth.isAuthenticated && !isDemo) {
			connect(refreshAuth);
		} else {
			disconnect();
		}
		return disconnect;
	}, [isLoading, isDemo, auth.isAuthenticated, refreshAuth]);

	const checkSessionExpired = useCallback(async () => {
		try {
			const current = await mutate(loadSession(PROFILE_URL), { revalidate: false });
			return !!current && "signedOut" in current && current.signedOut === "expired";
		} catch {
			return false;
		}
	}, [mutate]);

	useEffect(() => {
		if (!auth.isAuthenticated) {
			return;
		}
		confirmPendingLogin();
		// The profile tells whether the session ended or only that request was rejected
		setUnauthorizedHandler(() => void refreshAuth());
		return () => setUnauthorizedHandler(undefined);
	}, [auth.isAuthenticated, refreshAuth]);

	const channelRef = useRef<BroadcastChannel | null>(null);
	const prevAuthRef = useRef<boolean | null>(null);

	useEffect(() => {
		const channel = new BroadcastChannel(AUTH_BROADCAST_CHANNEL);
		channelRef.current = channel;

		channel.addEventListener("message", async (event: MessageEvent<{ type: string }>) => {
			if (event.data.type === "logout") {
				await mutate(SIGNED_OUT_BY_USER, false);
			} else if (event.data.type === "login") {
				await mutate();
			}
		});

		return () => {
			channel.close();
			channelRef.current = null;
		};
	}, [mutate]);

	useEffect(() => {
		if (isLoading) {
			return;
		}

		if (prevAuthRef.current === null) {
			prevAuthRef.current = auth.isAuthenticated;
			return;
		}

		if (prevAuthRef.current !== auth.isAuthenticated) {
			prevAuthRef.current = auth.isAuthenticated;
			// Other tabs notice an ended session on their own
			if (!auth.sessionEnded) {
				channelRef.current?.postMessage({ type: auth.isAuthenticated ? "login" : "logout" });
			}
		}
	}, [isLoading, auth.isAuthenticated, auth.sessionEnded]);

	const logout = useCallback(async () => {
		forgetLogin();
		await fetch(`${API_BASE}/auth/logout`, { method: "POST" });
		await mutate(SIGNED_OUT_BY_USER, false);
	}, [mutate]);

	const logoutEverywhere = useCallback(async () => {
		forgetLogin();
		await fetcher(`/auth/logout-all`, "POST");
		await mutate(SIGNED_OUT_BY_USER, false);
	}, [mutate]);

	const value = useMemo(
		() => ({ auth, logout, logoutEverywhere, refreshAuth, checkSessionExpired }),
		[auth, logout, logoutEverywhere, refreshAuth, checkSessionExpired],
	);

	return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
	const ctx = useContext(AuthContext);
	if (!ctx) {
		throw new Error("useAuth must be used within AuthProvider");
	}
	return ctx;
}

// Leaves a page that needs a login once the session ended.
export function useLeaveOnSessionEnd() {
	const { auth } = useAuth();
	const router = useRouter();

	useEffect(() => {
		if (auth.sessionEnded) {
			// Runs beforeLoad again, which goes to the login page
			void router.invalidate();
		}
	}, [auth.sessionEnded, router]);
}

export async function updateProfile(data: { name: string; email: string }): Promise<void> {
	await fetcher(`/auth/profile`, "PUT", data);
}
