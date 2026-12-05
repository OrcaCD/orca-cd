import WarningAlert from "@/components/alerts/warning-alert";
import type { ApplicationWarning } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";

function getApplicationWarningMessage(warning: ApplicationWarning): string | null {
	switch (warning.code) {
		case "invalid_compose":
			return m.applicationWarningInvalidCompose();
		case "unsupported_compose_feature":
			return warning.service
				? m.applicationWarningUnsupportedServiceFeature({
						service: warning.service,
						field: warning.field ?? "",
					})
				: m.applicationWarningUnsupportedFeature({ field: warning.field ?? "" });
		case "missing_restart_policy":
			return m.applicationWarningMissingRestart({ service: warning.service ?? "" });
		case "database_without_volume":
			return m.applicationWarningDatabaseWithoutVolume({ service: warning.service ?? "" });
		case "floating_image_reference":
			return m.applicationWarningFloatingImage({ service: warning.service ?? "" });
		case "privileged_container":
			return m.applicationWarningPrivilegedContainer({ service: warning.service ?? "" });
		case "host_network":
			return m.applicationWarningHostNetwork({ service: warning.service ?? "" });
		case "host_namespace":
			return m.applicationWarningHostNamespace({
				service: warning.service ?? "",
				field: warning.field ?? "",
			});
		default:
			return null;
	}
}

export function ComposeWarningsBanner({ warnings }: { warnings?: ApplicationWarning[] }) {
	const items = (warnings ?? []).flatMap((warning, index) => {
		const message = getApplicationWarningMessage(warning);
		return message
			? [
					{
						key: `${warning.code}-${warning.service ?? ""}-${warning.field ?? ""}-${index}`,
						message,
					},
				]
			: [];
	});

	if (items.length === 0) {
		return null;
	}

	return (
		<WarningAlert title={m.applicationWarningsTitle()}>
			<ul className="list-disc space-y-1 pl-4">
				{items.map((item) => (
					<li key={item.key}>{item.message}</li>
				))}
			</ul>
		</WarningAlert>
	);
}
