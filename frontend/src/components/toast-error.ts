import { toast } from "@/components/ui/toast";
import { errorMessage } from "@/lib/utils";

export function toastError(error: unknown, fallback: string): void {
	toast.add({ type: "error", title: errorMessage(error, fallback) });
}
