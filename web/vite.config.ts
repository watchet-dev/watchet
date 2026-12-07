import tailwindcss from '@tailwindcss/vite';
import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';

// The dev server proxies the API to a running hub. The hub answers 421 to a Host it does not
// know (S0-HTTP-11), so the proxy sends the hub's public host. Defaults fit a dev hub on this machine.
const hub = process.env.WATCHET_DEV_HUB ?? 'http://127.0.0.1:9091';
const hubHost = process.env.WATCHET_DEV_HUB_HOST ?? 'localhost:9091';

export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({
			compilerOptions: {
				// Force runes mode for the project, except for libraries. Can be removed in svelte 6.
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},
			// The hub embeds web/build (web/embed.go) and serves index.html for unknown paths (S0-WEB-2).
			adapter: adapter({ pages: 'build', assets: 'build', fallback: 'index.html', strict: true })
		})
	],
	server: {
		host: true,
		// The dev hub's host name; IPs and localhost pass Vite's host check by themselves.
		allowedHosts: ['localhost'],
		proxy: {
			'/api': { target: hub, headers: { host: hubHost } },
			'/dl': { target: hub, headers: { host: hubHost } }
		}
	}
});
