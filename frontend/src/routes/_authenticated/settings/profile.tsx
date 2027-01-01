import { TextField } from "@/components/form-fields";
import { createFileRoute } from "@tanstack/react-router";
import { useForm, useStore } from "@tanstack/react-form";
import { toast } from "@/components/ui/toast";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldGroup } from "@/components/ui/field";
import { Label } from "@/components/ui/label";
import { Button } from "@/components/ui/button";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select";
import { canEditProfile, useAuth, updateProfile } from "@/lib/auth";
import { RoleBadges } from "@/components/roles/role-badge";
import { StatusAlert } from "@/components/alerts/status-alert";
import { m } from "@/lib/paraglide/messages";
import { getLocale, locales, setLocale, toLocale, type Locale } from "@/lib/paraglide/runtime";
import { toastError } from "@/components/toast-error";
import { userProfileSchema } from "@/components/users/user-schema";

export const Route = createFileRoute("/_authenticated/settings/profile")({
	component: ProfileSettingsPage,
	head: () => ({
		meta: [
			{
				title: m.settingsProfileHeadTitle(),
			},
		],
	}),
});

const languages: Record<Locale, () => string> = {
	en: () => m.languageEnglish(),
	de: () => m.languageGerman(),
};

function ProfileSettingsPage() {
	const { auth, refreshAuth } = useAuth();

	const form = useForm({
		defaultValues: {
			name: auth.profile?.name ?? "",
			email: auth.profile?.email ?? "",
		},
		validators: { onSubmit: userProfileSchema },
		onSubmit: async ({ value }) => {
			try {
				await updateProfile(value);
				await refreshAuth();
				toast.add({ type: "success", title: m.profileUpdated() });
			} catch (err) {
				toastError(err, m.failedUpdateProfile());
			}
		},
	});
	const isSubmitting = useStore(form.store, (state) => state.isSubmitting);

	const canEdit = canEditProfile(auth.profile);

	function handleLanguageChange(value: string | null) {
		const locale = toLocale(value);
		if (locale && locale !== getLocale()) {
			// Reloads the page, as messages are also used outside of components.
			void setLocale(locale);
		}
	}

	return (
		<div className="flex flex-col gap-6">
			<Card>
				<CardHeader>
					<CardTitle>{m.personalInformation()}</CardTitle>
					{!canEdit && !auth.profile?.demo && (
						<CardDescription>
							<StatusAlert tone="warning" title={m.managedProfile()} className="mt-2">
								{m.managedProfileReadOnlyDescription()}
							</StatusAlert>
						</CardDescription>
					)}
				</CardHeader>
				<CardContent>
					<form
						className="max-w-xl"
						onSubmit={async (e) => {
							e.preventDefault();
							await form.handleSubmit();
						}}
					>
						<FieldGroup>
							<form.Field name="name">
								{(field) => (
									<TextField
										field={field}
										label={m.name()}
										disabled={!canEdit}
										autoComplete="name"
									/>
								)}
							</form.Field>
							<form.Field name="email">
								{(field) => (
									<TextField
										field={field}
										label={m.email()}
										type="email"
										disabled={!canEdit}
										autoComplete="email"
									/>
								)}
							</form.Field>
							<Field>
								<Button type="submit" disabled={isSubmitting || !canEdit} className="max-w-fit">
									{isSubmitting ? m.savingDots() : m.saveChanges()}
								</Button>
							</Field>
						</FieldGroup>
					</form>
				</CardContent>
			</Card>

			<Card>
				<CardHeader>
					<CardTitle>{m.roles()}</CardTitle>
					<CardDescription>{m.profileRolesDescription()}</CardDescription>
				</CardHeader>
				<CardContent>
					<RoleBadges roles={auth.profile?.roles ?? []} />
				</CardContent>
			</Card>

			<Card>
				<CardHeader>
					<CardTitle>{m.language()}</CardTitle>
					<CardDescription>{m.languageDescription()}</CardDescription>
				</CardHeader>
				<CardContent>
					<div className="max-w-xs space-y-2">
						<Label htmlFor="language-select">{m.language()}</Label>
						<Select
							value={getLocale()}
							onValueChange={handleLanguageChange}
							items={locales.map((locale) => ({
								label: languages[locale](),
								value: locale,
							}))}
						>
							<SelectTrigger id="language-select">
								<SelectValue placeholder={m.selectLanguage()} />
							</SelectTrigger>
							<SelectContent>
								{locales.map((locale) => (
									<SelectItem key={locale} value={locale}>
										{languages[locale]()}
									</SelectItem>
								))}
							</SelectContent>
						</Select>
					</div>
				</CardContent>
			</Card>
		</div>
	);
}
