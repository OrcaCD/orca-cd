import { createFileRoute } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import { useState } from "react";
import { useForm, useStore } from "@tanstack/react-form";
import { toast } from "@/components/ui/toast";
import { z } from "zod";
import { FieldGroup } from "@/components/ui/field";
import {
	tokenAuth,
	updateRepository,
	testRepositoryConnection,
	useRepository,
} from "@/lib/repositories";
import ErrorAlert from "@/components/alerts/error-alert";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Separator } from "@/components/ui/separator";
import { authTokenSchema } from "@/components/repositories/repository-form";
import { errorMessage } from "@/lib/utils";
import { TextField } from "@/components/form-fields";

export const Route = createFileRoute("/_authenticated/repositories/$id/settings/auth")({
	component: RepositoryAuthPage,
	head: () => ({
		meta: [{ title: `${m.pageRepositories()} - ${m.editRepositoryAuthShort()}` }],
	}),
});

const authSchema = z.object({
	authToken: authTokenSchema,
});

function RepositoryAuthPage() {
	const { id } = Route.useParams();
	const { data: repository } = useRepository(id);

	const [error, setError] = useState<string | undefined>();
	const { can } = usePermissions();
	const canUpdate = can("repository", "update", id);

	const form = useForm({
		defaultValues: {
			authToken: "",
		},
		validators: { onSubmit: authSchema },
		onSubmit: async ({ value }) => {
			try {
				const auth = tokenAuth(value.authToken);
				try {
					await testRepositoryConnection({
						url: repository!.url,
						provider: repository!.provider,
						...auth,
					});
				} catch (err) {
					setError(errorMessage(err, m.failedConnectRepository()));
					return;
				}
				await updateRepository(id, auth);
				toast.add({ type: "success", title: m.repositoryAuthUpdated() });
				form.reset();
			} catch {
				toast.add({ type: "error", title: m.failedUpdateRepository() });
			}
		},
	});

	const isLoading = useStore(form.store, (state) => state.isSubmitting);

	return (
		<div className="space-y-6">
			<Card>
				<CardHeader>
					<CardTitle>{m.editRepositoryAuth()}</CardTitle>
					<CardDescription>{m.editRepositoryAuthDescription()}</CardDescription>
				</CardHeader>
				<Separator />
				<CardContent>
					<form
						onSubmit={async (e) => {
							e.preventDefault();
							await form.handleSubmit();
						}}
					>
						<FieldGroup className="max-w-xl">
							<form.Field name="authToken" listeners={{ onChange: () => setError(undefined) }}>
								{(field) => (
									<TextField
										field={field}
										label={m.authToken()}
										hint={m.authTokenLeaveBlankHint()}
										type="password"
										placeholder={m.authTokenPlaceholder()}
										disabled={!canUpdate}
									/>
								)}
							</form.Field>
							{error && <ErrorAlert title={m.cantConnectToRepository()} error={error} />}
							{canUpdate && (
								<div className="flex flex-wrap gap-2 pt-2">
									<Button type="submit" disabled={isLoading || !repository}>
										{m.updateAuthentication()}
									</Button>
									<Button
										type="button"
										variant="outline"
										onClick={() => {
											setError(undefined);
											form.reset();
										}}
										disabled={isLoading}
									>
										{m.cancel()}
									</Button>
								</div>
							)}
						</FieldGroup>
					</form>
				</CardContent>
			</Card>
		</div>
	);
}
