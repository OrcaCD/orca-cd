import { useCallback, useEffect, useState } from "react";

function readChoice<T extends string>(key: string, choices: readonly T[]): T | undefined {
	try {
		const stored = localStorage.getItem(key);
		return choices.find((choice) => choice === stored);
	} catch {
		return undefined;
	}
}

/** A choice kept in local storage and shared between tabs. `choices` has to be a constant. */
export function useStoredChoice<T extends string>(
	key: string,
	choices: readonly T[],
	fallback: T,
): [T, (choice: T) => void] {
	const [current, setCurrent] = useState(() => readChoice(key, choices) ?? fallback);

	useEffect(() => {
		const onStorage = (event: StorageEvent) => {
			if (event.key !== key) {
				return;
			}
			const next = choices.find((choice) => choice === event.newValue);
			if (next) {
				setCurrent(next);
			}
		};

		window.addEventListener("storage", onStorage);
		return () => window.removeEventListener("storage", onStorage);
	}, [key, choices]);

	const choose = useCallback(
		(choice: T) => {
			try {
				localStorage.setItem(key, choice);
			} catch {
				// Without storage, the choice lasts until the page is reloaded.
			}
			setCurrent(choice);
		},
		[key],
	);

	return [current, choose];
}
