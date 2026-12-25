interface ValidatableForm<TName extends string> {
	validateField: (name: TName, cause: "submit") => unknown;
	state: { fieldMeta: Partial<Record<string, { errors: unknown[] }>> };
}

/**
 * Validates some fields of a form, such as those of a wizard step, and stops at the first invalid one.
 *
 * The errors are read from the form, as `validateField` leaves out those that the schema of the form
 * reports for a field without own validators, or for a value nested in the field.
 */
export async function validateFields<TName extends string>(
	form: ValidatableForm<TName>,
	names: readonly TName[],
): Promise<boolean> {
	for (const name of names) {
		await form.validateField(name, "submit");
		const isInvalid = Object.entries(form.state.fieldMeta).some(
			([key, meta]) => (key === name || key.startsWith(`${name}.`)) && meta?.errors.length,
		);
		if (isInvalid) {
			return false;
		}
	}
	return true;
}
