import { useEffect, useState } from "react";

/** Whether something was copied in the last two seconds, to confirm it on the button. */
export function useCopied(): [boolean, () => void] {
	const [copied, setCopied] = useState(false);

	useEffect(() => {
		if (!copied) {
			return;
		}
		const timeout = setTimeout(() => setCopied(false), 2000);
		return () => clearTimeout(timeout);
	}, [copied]);

	return [copied, () => setCopied(true)];
}
