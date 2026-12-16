import { createFileRoute, redirect } from "@tanstack/react-router";

export const Route = createFileRoute("/_authenticated/agents/$id/settings/")({
	beforeLoad({ params }) {
		throw redirect({ to: "/agents/$id/settings/general", params: { id: params.id } });
	},
});
