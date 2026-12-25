import type { ReactNode } from "react";
import { CardStackSkeleton } from "@/components/resources/collection-states";
import { useApplication, type Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";

export interface LoadedApplicationProps {
	application: Application;
	/**
	 * Has to be awaited before a form is reset. Until the cache is updated, the form
	 * would fall back to the values from before it was saved.
	 */
	onUpdated: (application: Application) => Promise<unknown>;
}

/** Renders a page once the application is loaded, so forms can start with its values. The layout shows load errors. */
export function ApplicationLoader({
	id,
	heights,
	children,
}: {
	id: string;
	/** Heights of the cards, for the placeholders shown while loading. */
	heights: string[];
	children: (props: LoadedApplicationProps) => ReactNode;
}) {
	const { data: application, mutate } = useApplication(id);

	if (!application) {
		return <CardStackSkeleton label={m.loadingDots()} heights={heights} />;
	}
	return children({
		application,
		onUpdated: (updated) => mutate(updated, { revalidate: false }),
	});
}
