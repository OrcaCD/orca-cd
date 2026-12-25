import { ComposeWarningsBanner } from "@/components/applications/compose-warnings-banner";
import { ResourceDetailLayout, type ResourcePageGroup } from "@/components/sidebar-layout";
import { useApplication } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { createFileRoute } from "@tanstack/react-router";
import {
	Activity,
	History,
	Info,
	Settings,
	ImageDown,
	Braces,
	RotateCcw,
	Container,
} from "lucide-react";

export const Route = createFileRoute("/_authenticated/applications/$id")({
	component: ApplicationsLayout,
});

const pageGroups: ResourcePageGroup[] = [
	{
		title: () => m.management(),
		pages: [
			{
				title: () => m.details(),
				icon: Info,
				to: "/applications/$id/details",
			},
			{
				title: () => m.healthTitle(),
				icon: Activity,
				to: "/applications/$id/health",
			},
			{
				title: () => m.monitoringTitle(),
				icon: Container,
				to: "/applications/$id/monitoring",
			},
			{
				title: () => m.applicationHistory(),
				icon: History,
				to: "/applications/$id/history",
			},
		],
	},
	{
		title: () => m.settings(),
		breadcrumbTitle: () => m.settings(),
		pages: [
			{
				title: () => m.general(),
				icon: Settings,
				to: "/applications/$id/settings/general",
			},
			{
				title: () => m.imageUpdatesSectionTitle(),
				icon: ImageDown,
				to: "/applications/$id/settings/image-polling",
			},
			{
				title: () => m.envTitle(),
				icon: Braces,
				to: "/applications/$id/settings/environment",
			},
			{
				title: () => m.rollbackSettingsTitle(),
				icon: RotateCcw,
				to: "/applications/$id/settings/rollback",
			},
		],
	},
];

function ApplicationsLayout() {
	const { id } = Route.useParams();
	const { data: application, error } = useApplication(id);

	return (
		<ResourceDetailLayout
			kind="application"
			id={id}
			resource={application}
			error={error}
			errorTexts={{
				notFound: m.applicationNotFoundTitle(),
				notFoundDescription: m.applicationNotFoundDescription(),
				back: m.applicationBackToApplications(),
				failed: m.applicationDetailsLoadFailed(),
			}}
			groups={pageGroups}
			banner={<ComposeWarningsBanner warnings={application?.warnings} />}
		/>
	);
}
