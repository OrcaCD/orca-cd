import { m } from "@/lib/paraglide/messages";
import { errorMessage } from "@/lib/utils";
import { StatusAlert } from "./status-alert";

/** Shows an error or its message, which the hub sends in lower case. */
export default function ErrorAlert({
	title = m.errorAlertTitle(),
	error,
}: {
	title?: string;
	error: unknown;
}) {
	const message = errorMessage(error, typeof error === "string" ? error : "");
	return (
		<StatusAlert tone="error" title={title} className="mt-2">
			{message
				? message.charAt(0).toUpperCase() + message.slice(1)
				: m.errorAlertDefaultDescription()}
		</StatusAlert>
	);
}
