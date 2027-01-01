import { createFileRoute } from "@tanstack/react-router";
import { useFetch } from "@/lib/api";
import { type UserDetail } from "@/lib/users";
import { UserDataTable } from "@/components/users/user-table";
import { columns } from "@/components/users/user-columns";
import { m } from "@/lib/paraglide/messages";
import { ResourceTableSkeleton } from "@/components/resources/collection-states";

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
	const { data: users, isLoading } = useFetch<UserDetail[]>("/admin/users");

	return (
		<div className="flex flex-col gap-6">
			{isLoading ? (
				<ResourceTableSkeleton label={m.loadingUsers()} />
			) : (
				<UserDataTable columns={columns} data={users || []} />
			)}
		</div>
	);
}
