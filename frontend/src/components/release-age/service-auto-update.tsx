import { useState } from "react";
import { Switch } from "@/components/ui/switch";
import { toast } from "@/components/ui/toast";
import { updateServiceAutoUpdate, type Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";

// ServiceAutoUpdateSwitch turns the automatic image updates of a compose service
// on or off. A service without them keeps its image until a pull names it.
export function ServiceAutoUpdateSwitch({
	applicationId,
	service,
	enabled,
	disabled,
	onUpdated,
}: {
	applicationId: string;
	service: string;
	enabled: boolean;
	disabled: boolean;
	onUpdated: (application: Application) => Promise<unknown>;
}) {
	const [saving, setSaving] = useState(false);

	async function save(checked: boolean) {
		setSaving(true);
		try {
			await onUpdated(await updateServiceAutoUpdate(applicationId, service, checked));
			toast.add(
				checked
					? { type: "success", title: m.autoUpdateServiceOn({ service }) }
					: {
							type: "success",
							title: m.autoUpdateServiceOff({ service }),
							description: m.autoUpdateServiceOffDescription(),
						},
			);
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedSaveApplication(),
			});
		} finally {
			setSaving(false);
		}
	}

	return (
		<Switch
			checked={enabled}
			disabled={saving || disabled}
			aria-label={m.autoUpdateServiceLabel({ service })}
			onCheckedChange={(checked) => void save(checked)}
		/>
	);
}
