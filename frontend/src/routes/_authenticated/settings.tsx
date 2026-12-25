import { createFileRoute } from "@tanstack/react-router";
import { Key, KeyRound, User } from "lucide-react";
import { SectionLayout, type SectionPage } from "@/components/sidebar-layout";
import { m } from "@/lib/paraglide/messages";

export const Route = createFileRoute("/_authenticated/settings")({
	component: () => (
		<SectionLayout title={m.settings()} sidebarTitle={m.userSettings()} pages={settingsPages} />
	),
});

const settingsPages: SectionPage[] = [
	{
		title: () => m.profile(),
		icon: User,
		to: "/settings/profile",
	},
	{
		title: () => m.security(),
		icon: Key,
		to: "/settings/security",
	},
	{
		title: () => m.apiTokens(),
		icon: KeyRound,
		to: "/settings/api-tokens",
	},
];
