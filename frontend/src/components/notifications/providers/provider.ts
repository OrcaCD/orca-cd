import type { ComponentProps } from "react";

type ProviderValues = Record<string, string | boolean>;

export interface ProviderField<V extends ProviderValues> {
	name: keyof V & string;
	label: () => string;
	placeholder?: () => string;
	/** Attributes of the input. Fields with a boolean value are shown as a switch instead. */
	input?: Pick<ComponentProps<"input">, "type" | "inputMode" | "min" | "max" | "step">;
	/** Shows a text area with these classes instead of an input. */
	textareaClass?: string;
	description?: () => string;
	docs?: { url: string; label: () => string };
	/** The error when the field is empty. Fields without one are marked as optional. */
	required?: () => string;
	/** Returns the error of a trimmed value, and only gets an empty one if the field is optional. */
	validate?: (value: string, values: V) => string | undefined;
}

export interface NotificationProvider<V extends ProviderValues> {
	/** Initial values of the fields. The names are unique, as one form holds the fields of all providers. */
	defaults: V;
	fields: ProviderField<V>[];
	note?: () => string;
	/** Builds the config the hub expects from valid values. */
	buildConfig: (values: V) => string;
}

/** Lets TypeScript infer the names of the fields from the defaults. */
export function defineProvider<V extends ProviderValues>(
	provider: NotificationProvider<V>,
): NotificationProvider<V> {
	return provider;
}

/** Leaves an empty value out of the JSON config. */
export function optional(value: string): string | undefined {
	return value.trim() || undefined;
}

export function isIntegerBetween(value: string, min: number, max: number): boolean {
	return /^-?\d+$/.test(value) && Number(value) >= min && Number(value) <= max;
}

export function parseUrl(value: string): URL | null {
	return URL.canParse(value) ? new URL(value) : null;
}

export function isHttpUrl(value: string): boolean {
	const protocol = parseUrl(value)?.protocol;
	return protocol === "http:" || protocol === "https:";
}
