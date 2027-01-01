import { Link, Outlet } from "@tanstack/react-router";
import ErrorAlert from "@/components/alerts/error-alert";
import { EmptyState } from "@/components/empty-state";
import { buttonVariants } from "@/components/ui/button";
import { ApiError } from "@/lib/api";
import { resourceIcons } from "@/lib/permission-labels";
import { resourcePaths } from "@/lib/navigation";
import type { ResourceKind } from "./collection-states";

/** The resources with their own pages. */
export type DetailedResourceKind = Exclude<ResourceKind, "notification">;

export interface ResourceErrorTexts {
	notFound: string;
	notFoundDescription: string;
	back: string;
	failed: string;
}

/** The pages of a resource, or the reason why it could not be loaded. */
export function ResourceOutlet({
	resource,
	error,
	kind,
	texts,
}: {
	resource: object | undefined;
	error: unknown;
	kind: DetailedResourceKind;
	texts: ResourceErrorTexts;
}) {
	if (resource || !error) {
		return <Outlet />;
	}
	if (error instanceof ApiError && (error.status === 404 || error.status === 403)) {
		return (
			<EmptyState
				icon={resourceIcons[kind]}
				title={texts.notFound}
				description={texts.notFoundDescription}
				action={
					<Link to={resourcePaths[kind]} className={buttonVariants({ variant: "outline" })}>
						{texts.back}
					</Link>
				}
			/>
		);
	}
	return <ErrorAlert title={texts.failed} error={error} />;
}
