import type { HotkeySequence } from "@tanstack/react-hotkeys";
import type { FileRoutesByTo } from "@/routeTree.gen";
import { LayoutDashboard, type LucideIcon } from "lucide-react";
import { m } from "./paraglide/messages";
import { resourceIcons, resourceLabels } from "./permission-labels";

export interface NavTarget {
	to: keyof FileRoutesByTo;
	label: () => string;
	hotkey: HotkeySequence;
}

interface NavPage extends NavTarget {
	icon: LucideIcon;
}

export const overviewPage: NavPage = {
	to: "/",
	icon: LayoutDashboard,
	label: () => m.pageOverview(),
	hotkey: ["G", "O"],
};

export const resourcePaths = {
	application: "/applications",
	agent: "/agents",
	repository: "/repositories",
	notification: "/notifications",
} as const;

type NavResource = keyof typeof resourcePaths;

/** The pages listed in the navigation, for users who can read any of their resources. */
export const resourcePages: (NavPage & { resource: NavResource })[] = [
	resourcePage("application", ["G", "A"]),
	resourcePage("agent", ["G", "N"]),
	resourcePage("repository", ["G", "R"]),
	resourcePage("notification", ["G", "T"]),
];

function resourcePage(
	resource: NavResource,
	hotkey: HotkeySequence,
): NavPage & { resource: NavResource } {
	return {
		to: resourcePaths[resource],
		resource,
		icon: resourceIcons[resource],
		label: resourceLabels[resource],
		hotkey,
	};
}

export const settingsPage: NavTarget = {
	to: "/settings",
	label: () => m.userSettings(),
	hotkey: ["G", "S"],
};

export const adminPage: NavTarget = {
	to: "/admin",
	label: () => m.navAdmin(),
	hotkey: ["G", "M"],
};
