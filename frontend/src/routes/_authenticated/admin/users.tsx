import { createFileRoute } from "@tanstack/react-router";
import { useUsers } from "@/lib/users";
import { UserTable } from "@/components/users/user-table";
import { m } from "@/lib/paraglide/messages";
import { ResourceTableSkeleton } from "@/components/resources/collection-states";
import ErrorAlert from "@/components/alerts/error-alert";

export const Route = createFileRoute("/_authenticated/admin/users")({
	component: UsersPage,
	head: () => ({
		meta: [
			{
				title: `${m.admin()} - ${m.adminUserManagement()}`,
			},
		],
	}),
});

function UsersPage() {
	const { data: users, error, isLoading } = useUsers();

	return (
		<div className="flex flex-col gap-6">
			{isLoading ? (
				<ResourceTableSkeleton label={m.loadingUsers()} />
			) : error && !users ? (
				<ErrorAlert title={m.somethingWentWrong()} error={error} />
			) : (
				<UserTable users={users ?? []} />
			)}
		</div>
	);
}
