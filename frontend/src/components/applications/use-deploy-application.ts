import { useToastAction } from "@/components/use-toast-action";
import { deployApplication } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";

export function useDeployApplication(id: string) {
	return useToastAction(() => deployApplication(id), {
		success: m.deploymentStarted(),
		error: m.failedDeployApplication(),
	});
}
