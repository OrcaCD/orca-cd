import { createFileRoute, Outlet, redirect } from "@tanstack/react-router";
import { useLeaveOnSessionEnd } from "@/lib/auth";
import { forgetLoginRedirect, rememberLoginRedirect, takeLoginRedirect } from "@/lib/login";

export const Route = createFileRoute("/_authenticated")({
	beforeLoad: ({ context, location }) => {
		if (!context.auth.isAuthenticated) {
			if (location.href === "/") {
				forgetLoginRedirect();
			} else {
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
	useLeaveOnSessionEnd();
	return <Outlet />;
}
