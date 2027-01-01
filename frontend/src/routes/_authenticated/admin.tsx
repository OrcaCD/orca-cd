import { createFileRoute, redirect } from "@tanstack/react-router";
import { Activity, Hourglass, IdCard, Info, KeyRound, Logs, ShieldUser, Users } from "lucide-react";
import { SectionLayout, type SectionPage } from "@/components/sidebar-layout";
import { m } from "@/lib/paraglide/messages";

export const Route = createFileRoute("/_authenticated/admin")({
	beforeLoad: ({ context }) => {
		if (!context.auth.isAdmin) {
			throw redirect({ to: "/" });
		}
	},
	component: () => <SectionLayout title={m.admin()} pages={adminPages} />,
});

const adminPages: SectionPage[] = [
	{
		title: () => m.adminSystemInfo(),
		icon: Info,
		to: "/admin/system-info",
	},
	{
		title: () => m.diagnostics(),
		icon: Activity,
		to: "/admin/diagnostics",
	},
	{
		title: () => m.adminOidcProviders(),
		icon: IdCard,
		to: "/admin/oidc-providers",
	},
	{
		title: () => m.adminUserManagement(),
		icon: Users,
		to: "/admin/users",
	},
	{
		title: () => m.adminRoles(),
		icon: ShieldUser,
		to: "/admin/roles",
	},
	{
		title: () => m.apiTokens(),
		icon: KeyRound,
		to: "/admin/api-tokens",
	},
	{
		title: () => m.adminAuditLog(),
		icon: Logs,
		to: "/admin/audit-log",
	},
	{
		title: () => m.adminReleaseAge(),
		icon: Hourglass,
		to: "/admin/release-age",
	},
];
