import { useHotkeys } from "@tanstack/react-hotkeys";
import { useNavigate } from "@tanstack/react-router";
import type { NavTarget } from "@/lib/navigation";

export function useNavigationHotkeys(targets: NavTarget[]) {
	const navigate = useNavigate();
	useHotkeys(
		targets.map(({ hotkey, to }) => ({ hotkey, callback: () => void navigate({ to }) })),
		{ ignoreInputs: true },
	);
}
