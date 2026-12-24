import { getLocale, type Locale } from "@/lib/paraglide/runtime";
import { z } from "zod";

const zodLocaleLoaders: Record<Locale, () => Promise<{ default: typeof z.locales.en }>> = {
	en: () => import("zod/v4/locales/en.js"),
	de: () => import("zod/v4/locales/de.js"),
};

export function initializeI18n() {
	const locale = getLocale();
	document.documentElement.lang = locale;
	// Not awaited, so it doesn't hold up the first render.
	void loadZodLocale(locale);
}

async function loadZodLocale(locale: Locale) {
	try {
		const { default: createLocale } = await zodLocaleLoaders[locale]();
		z.config(createLocale());
	} catch (error) {
		// oxlint-disable-next-line no-console
		console.warn(`Failed to load zod locale for ${locale}:`, error);
	}
}
