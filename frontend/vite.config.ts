import { defineConfig, loadEnv } from "vite";
import { devtools } from "@tanstack/devtools-vite";
import viteReact from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { paraglideVitePlugin } from "@inlang/paraglide-js";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import { fileURLToPath, URL } from "node:url";
import { compression } from "vite-plugin-compression2";

function hubProxy(mode: string) {
	const backendDir = fileURLToPath(new URL("../backend", import.meta.url));
	const port = loadEnv(mode, backendDir, "PORT").PORT || "8080";
	const target = `http://localhost:${port}`;

	return {
		"/api": { target, changeOrigin: true },
		// The OAuth metadata MCP clients look for
		"/.well-known/oauth-": { target, changeOrigin: true },
	};
}

// https://vitejs.dev/config/
export default defineConfig(({ mode }) => ({
	plugins: [
		paraglideVitePlugin({
			project: "./project.inlang",
			outdir: "./src/lib/paraglide",
			strategy: ["localStorage", "preferredLanguage", "baseLocale"],
			localStorageKey: "orca-locale",
		}),
		devtools(),
		tanstackRouter({
			target: "react",
			autoCodeSplitting: true,
		}),
		viteReact(),
		tailwindcss(),
		compression({
			algorithms: ["gzip", "brotli", "zstd"],
		}),
	],
	resolve: {
		alias: {
			"@": fileURLToPath(new URL("./src", import.meta.url)),
		},
	},
	server: {
		allowedHosts: true,
		...(mode === "development" && { proxy: hubProxy(mode) }),
	},
}));
