import tailwindcss from '@tailwindcss/vite';
import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import type { ProxyOptions } from 'vite';
import { defineConfig } from 'vitest/config';

// The dev server proxies the API to a running hub. The hub answers 421 to a Host it does not
// know (S0-HTTP-11), so the proxy sends the hub's public host. Over plain http on a LAN or Tailscale
// address the browser sends no Sec-Fetch-Site, so the hub's cross-origin check compares Origin with
// Host and answers 403; the proxy rewrites Origin to the hub's host as well. Defaults fit a dev hub
// on this machine; set WATCHET_DEV_HUB_HOST to the hub's public host when it is reached by a name.
const hub = process.env.WATCHET_DEV_HUB ?? 'http://127.0.0.1:9091';
const hubHost = process.env.WATCHET_DEV_HUB_HOST ?? 'localhost:9091';
// The dev server is opened by the same machine name as the hub; IPs and localhost pass Vite's host
// check by themselves.
const hubHostname = new URL(`http://${hubHost}`).hostname;
const toHub: ProxyOptions = {
	target: hub,
	headers: { host: hubHost },
	configure: (proxy) =>
		proxy.on('proxyReq', (req) => {
			if (req.getHeader('origin')) req.setHeader('origin', `http://${hubHost}`);
		})
};

export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({
			compilerOptions: {
				// Force runes mode for the project, except for libraries. Can be removed in svelte 6.
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},
			// The hub embeds web/build (web/embed.go) and serves index.html for unknown paths (S0-WEB-2), and
			// the .br and .gz copies that precompress writes to browsers that accept them (S0-WEB-4).
			adapter: adapter({
				pages: 'build',
				assets: 'build',
				fallback: 'index.html',
				precompress: true,
				strict: true
			})
		})
	],
	build: {
		// Vite inlines small font subsets as data: URIs, and the hub's CSP (font-src falls back to
		// default-src 'self') blocks them. Fonts always ship as files instead.
		assetsInlineLimit: (file) => (/\.(woff2?|ttf|otf)$/.test(file) ? false : undefined),
		// The inventory of bundled npm packages for the license notices (tools/notices, S8-LIC-2). SvelteKit does not
		// copy .vite into web/build, so the hub never serves it.
		license: { fileName: '.vite/licenses.json' }
	},
	server: {
		host: true,
		allowedHosts: [hubHostname],
		proxy: {
			'/api': toHub,
			'/dl': toHub
		}
	},
	// Unit tests for pure logic only (AGENTS.md "Tests"); components are covered by svelte-check.
	test: { include: ['src/**/*.test.ts'], environment: 'node' }
});
