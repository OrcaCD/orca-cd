import { useState } from "react";
import { toastError } from "@/components/toast-error";
import { toast } from "@/components/ui/toast";

/** Runs the action of a button and reports how it went. */
export function useToastAction(
	action: () => Promise<unknown>,
	{ success, error }: { success: string; error: string },
) {
	const [pending, setPending] = useState(false);

	async function run() {
		setPending(true);
		try {
			await action();
			toast.add({ type: "success", title: success });
		} catch (err) {
			toastError(err, error);
		} finally {
			setPending(false);
		}
	}

	return { pending, run };
}
