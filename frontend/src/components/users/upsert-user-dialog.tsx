import { CheckboxField, TextField } from "@/components/form-fields";
import { Pencil, Plus, ShieldCheck, Users } from "lucide-react";
import ErrorAlert from "@/components/alerts/error-alert";
import { Button } from "@/components/ui/button";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
	ResponsiveDialogTrigger,
} from "@/components/responsive-dialog";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { createUser, updateUser, type UserDetail } from "@/lib/users";
import { useState } from "react";
import { useForm, useStore } from "@tanstack/react-form";
import { toast } from "@/components/ui/toast";
import { z } from "zod";
import {
	Field,
	FieldContent,
	FieldDescription,
	FieldGroup,
	FieldLabel,
	FieldTitle,
} from "@/components/ui/field";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import CopyValueDialog from "@/components/dialogs/copy-value-dialog";
import { m } from "@/lib/paraglide/messages";
import { toggled } from "@/lib/utils";
import { roleDescription, roleName, type Role, useRoles } from "@/lib/roles";
import { toastError } from "@/components/toast-error";
import { userProfileSchema } from "@/components/users/user-schema";

// The provider of managed users may set a name or email the validation would reject,
// and only their roles can be changed anyway.
function userSchema(isManaged: boolean) {
	const profile = isManaged ? { name: z.string(), email: z.string() } : userProfileSchema.shape;
	return z.object({ ...profile, roleIds: z.array(z.string()), resetPasskeys: z.boolean() });
}

function manualRoleIds(user: UserDetail | null, roles: Role[]): string[] {
	if (user) {
		return user.roles.filter((role) => role.sources.includes("manual")).map((role) => role.id);
	}
	// New users get the default role, like users created by an OIDC login
	const defaultRole = roles.find((role) => role.builtIn === "user");
	return defaultRole ? [defaultRole.id] : [];
}

export default function UpsertUserDialog({ user }: { user: UserDetail | null }) {
	const [open, setOpen] = useState(false);
	const [enrollmentToken, setEnrollmentToken] = useState<string | null>(null);

	return (
		<>
			<ResponsiveDialog open={open} onOpenChange={(nextOpen) => setOpen(nextOpen)}>
				<ResponsiveDialogTrigger
					nativeButton={!user}
					render={
						user ? (
							<DropdownMenuItem>
								<Pencil className="h-4 w-4" />
								{m.edit()}
							</DropdownMenuItem>
						) : (
							<Button>
								<Plus className="mr-2 h-4 w-4" />
								{m.addUser()}
							</Button>
						)
					}
				/>
				<ResponsiveDialogContent className="sm:max-w-106.25">
					<ResponsiveDialogHeader>
						<ResponsiveDialogTitle>{user ? m.editUser() : m.addUser()}</ResponsiveDialogTitle>
						<ResponsiveDialogDescription className="py-2">
							{user ? m.editUserDescription() : m.addUserDescription()}
						</ResponsiveDialogDescription>
					</ResponsiveDialogHeader>

					{/* Mounted only while the dialog is open, so the roles are not fetched for every row */}
					<UserForm
						user={user}
						onClose={() => setOpen(false)}
						onEnrollmentGenerated={setEnrollmentToken}
					/>
				</ResponsiveDialogContent>
			</ResponsiveDialog>

			<CopyValueDialog
				open={enrollmentToken !== null}
				onOpenChange={(nextOpen) => {
					if (!nextOpen) {
						setEnrollmentToken(null);
					}
				}}
				title={m.enrollmentCode()}
				description={m.copyEnrollmentCodeNow()}
				label={m.enrollmentCode()}
				value={enrollmentToken ?? ""}
				inputId="enrollment-code"
				copyTitle={m.copyEnrollmentCode()}
			/>
		</>
	);
}

function UserForm(props: {
	user: UserDetail | null;
	onClose: () => void;
	onEnrollmentGenerated: (code: string) => void;
}) {
	const { data: roles, error } = useRoles();

	if (error) {
		return <ErrorAlert title={m.rolesLoadFailed()} error={error} />;
	}
	// The default role of new users is only known once the roles are loaded
	if (!roles) {
		return (
			<div className="flex flex-col gap-4">
				<Skeleton className="h-9 w-full" />
				<Skeleton className="h-9 w-full" />
				<Skeleton className="h-24 w-full" />
			</div>
		);
	}

	return <UserFormFields {...props} roles={roles} />;
}

function UserFormFields({
	user,
	roles,
	onClose,
	onEnrollmentGenerated,
}: {
	user: UserDetail | null;
	roles: Role[];
	onClose: () => void;
	onEnrollmentGenerated: (code: string) => void;
}) {
	const isEditing = !!user;
	// The profile of OIDC users is managed by their provider, only their roles can change
	const isManaged = isEditing && !user.isLocal;
	const oidcRoleIds = new Set(
		user?.roles.filter((role) => role.sources.includes("oidc")).map((role) => role.id) ?? [],
	);
	const initialRoleIds = manualRoleIds(user, roles);

	const form = useForm({
		defaultValues: {
			name: user?.name ?? "",
			email: user?.email ?? "",
			roleIds: initialRoleIds,
			resetPasskeys: false,
		},
		validators: {
			onSubmit: userSchema(isManaged),
		},
		onSubmit: async ({ value }) => {
			try {
				const { resetPasskeys, ...profile } = value;
				const { enrollmentToken } = user
					? await updateUser(user.id, value)
					: await createUser(profile);
				toast.add({
					type: "success",
					title: !user
						? m.userCreated()
						: resetPasskeys
							? m.userUpdatedAndPasskeysReset()
							: m.userUpdated(),
				});
				if (enrollmentToken) {
					onEnrollmentGenerated(enrollmentToken);
				}

				onClose();
			} catch (err) {
				toastError(err, m.failedSaveUser());
			}
		},
	});
	const isSubmitting = useStore(form.store, (state) => state.isSubmitting);

	return (
		<form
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
							placeholder={m.fullNamePlaceholder()}
							disabled={isManaged}
							autoFocus={!isManaged}
						/>
					)}
				</form.Field>
				<form.Field name="email">
					{(field) => (
						<TextField
							field={field}
							label={m.email()}
							type="email"
							placeholder={m.emailPlaceholder()}
							disabled={isManaged}
						/>
					)}
				</form.Field>
				<form.Field name="roleIds">
					{(field) => (
						<Field>
							<Label>{m.roles()}</Label>
							<FieldDescription>{m.userRolesDescription()}</FieldDescription>
							<div className="flex max-h-64 flex-col gap-2 overflow-y-auto">
								{roles.map((role) => {
									const fromOIDC = oidcRoleIds.has(role.id);
									// A role that was also assigned by hand can still be unassigned
									const locked = fromOIDC && !initialRoleIds.includes(role.id);
									const checked = locked || field.state.value.includes(role.id);
									return (
										<FieldLabel key={role.id} htmlFor={`user-role-${role.id}`}>
											<Field orientation="horizontal" data-disabled={locked || undefined}>
												<Checkbox
													id={`user-role-${role.id}`}
													checked={checked}
													disabled={locked}
													onCheckedChange={() =>
														field.handleChange(toggled(field.state.value, role.id))
													}
												/>
												<FieldContent>
													<FieldTitle>
														{role.builtIn === "admin" && <ShieldCheck className="size-4" />}
														{roleName(role)}
														{fromOIDC && (
															<Badge variant="outline">
																<Users />
																{m.oidcGroup()}
															</Badge>
														)}
													</FieldTitle>
													{roleDescription(role) && (
														<FieldDescription>{roleDescription(role)}</FieldDescription>
													)}
												</FieldContent>
											</Field>
										</FieldLabel>
									);
								})}
							</div>
						</Field>
					)}
				</form.Field>
				{isEditing && !isManaged && (
					<form.Field name="resetPasskeys">
						{(field) => (
							<CheckboxField
								field={field}
								label={m.resetPasskeys()}
								hint={m.resetPasskeysDescription()}
							/>
						)}
					</form.Field>
				)}

				<div className="flex gap-2 pt-2">
					<Button type="submit" disabled={isSubmitting}>
						{isSubmitting ? m.savingDots() : isEditing ? m.updateUser() : m.createUser()}
					</Button>
					<Button type="button" variant="outline" onClick={onClose} disabled={isSubmitting}>
						{m.cancel()}
					</Button>
				</div>
			</FieldGroup>
		</form>
	);
}
