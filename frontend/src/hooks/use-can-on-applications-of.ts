import { useCallback } from "react";
import { useApplications } from "@/lib/applications";
import { usePermissions } from "@/lib/permissions";
import type { PermissionAction } from "@/lib/roles";

// Returns whether an action is allowed on all applications of a repository or
// agent, which the hub checks when syncing or deleting it. Grants on single
// applications only count when the user can see all of them.
export function useCanOnApplicationsOf(by: "repositoryId" | "agentId") {
	const { can } = usePermissions();
	const { data: applications } = useApplications();
	return useCallback(
		(id: string, action: PermissionAction, appCount: number | undefined) => {
			if (appCount === 0 || can("application", action)) {
				return true;
			}
			const visible = applications?.filter((app) => app[by] === id) ?? [];
			return (
				appCount !== undefined &&
				visible.length === appCount &&
				visible.every((app) => can("application", action, app.id))
			);
		},
		[applications, by, can],
	);
}
