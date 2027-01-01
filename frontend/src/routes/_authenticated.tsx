import { useEffect } from "react";
import { createFileRoute, Outlet, redirect, useRouter } from "@tanstack/react-router";
import { useAuth } from "@/lib/auth";
import { rememberLoginRedirect, takeLoginRedirect } from "@/lib/login";

export const Route = createFileRoute("/_authenticated")({
	beforeLoad: ({ context, location }) => {
		if (!context.auth.isAuthenticated) {
			if (location.href !== "/") {
				rememberLoginRedirect(location.href);
			}
			throw redirect({
				to: "/login",
			});
		}
		// Back to the page the user had to log in for. Reloading the page keeps
		// the query of the consent page as the client sent it.
		const loginRedirect = takeLoginRedirect();
		if (loginRedirect) {
			throw redirect({ href: loginRedirect, reloadDocument: true });
		}
	},
	component: AuthenticatedLayout,
});

function AuthenticatedLayout() {
	const { auth } = useAuth();
	const router = useRouter();

	useEffect(() => {
		if (auth.sessionEnded) {
			// Runs beforeLoad again, which goes to the login page
			void router.invalidate();
		}
	}, [auth.sessionEnded, router]);

	return <Outlet />;
}
