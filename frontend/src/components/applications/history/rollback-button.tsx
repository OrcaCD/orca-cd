import { RotateCcw } from "lucide-react";
import ConfirmationDialog from "@/components/dialogs/confirm-dialog";
import { Button } from "@/components/ui/button";
import type { RestorableEvent } from "@/lib/application-events";
import { rollbackApplication } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { shortCommit } from "@/lib/utils";
import { useToastAction } from "@/components/use-toast-action";

export function RollbackButton({
	applicationId,
	event,
	deploying,
}: {
	applicationId: string;
	event: RestorableEvent;
	deploying: boolean;
}) {
	const { can } = usePermissions();
	const rollback = useToastAction(() => rollbackApplication(applicationId, event.deploymentId), {
		success: m.rollbackStarted(),
		error: m.failedRollbackApplication(),
	});
	if (!can("application", "rollback", applicationId)) {
		return null;
	}

	const commit = shortCommit(event.commitHash ?? "");
	const label = (
		<>
			<RotateCcw />
			{m.rollBack()}
		</>
	);

	if (deploying) {
		return (
			<Button variant="outline" size="sm" disabled title={m.rollbackDeploymentInProgress()}>
				{label}
			</Button>
		);
	}

	return (
		<ConfirmationDialog
			onConfirm={rollback.run}
			title={m.rollbackConfirmTitle({ commit })}
			description={m.rollbackConfirmDescription()}
			confirmText={m.rollBack()}
			triggerText={label}
			triggerProps={{ variant: "outline", size: "sm" }}
		/>
	);
}
