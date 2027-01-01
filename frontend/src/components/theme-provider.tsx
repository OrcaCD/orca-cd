import {
	createContext,
	use,
	useCallback,
	useEffect,
	useMemo,
	useState,
	type ReactNode,
} from "react";

type Theme = "dark" | "light";

const storageKey = "orca-theme";

function initialTheme(): Theme {
	const stored = localStorage.getItem(storageKey);
	if (stored === "system") {
		return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
	}
	return stored === "light" ? "light" : "dark";
}

const ThemeContext = createContext<{ theme: Theme; toggleTheme: () => void } | null>(null);

export function ThemeProvider({ children }: { children: ReactNode }) {
	const [theme, setTheme] = useState(initialTheme);

	useEffect(() => {
		const root = document.documentElement;
		root.classList.remove("light", "dark");
		root.classList.add(theme);
	}, [theme]);

	const toggleTheme = useCallback(() => {
		const next = theme === "dark" ? "light" : "dark";
		const update = () => {
			localStorage.setItem(storageKey, next);
			setTheme(next);
		};
		// The transition sweeps the whole screen, so it is skipped when less motion is requested.
		const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
		if ("startViewTransition" in document && !reduceMotion) {
			document.startViewTransition(update);
		} else {
			update();
		}
	}, [theme]);

	const value = useMemo(() => ({ theme, toggleTheme }), [theme, toggleTheme]);

	return <ThemeContext value={value}>{children}</ThemeContext>;
}

export function useTheme() {
	const context = use(ThemeContext);
	if (!context) {
		throw new Error("useTheme must be used within a ThemeProvider");
	}
	return context;
}
