import { createFileRoute, redirect } from "@tanstack/react-router";

export const Route = createFileRoute("/_authenticated/agents/$id/")({
	beforeLoad({ params }) {
		throw redirect({ to: "/agents/$id/details", params: { id: params.id } });
	},
});
