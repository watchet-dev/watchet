import { goto } from '$app/navigation';
import { api, setUnauthenticatedHandler } from '#lib/api/http.js';
import type { Me, Role } from '#lib/api/types/core.js';
import { i18n } from '#lib/i18n/index.svelte.js';

class Auth {
	me = $state<Me | null>(null);
	/** true once the first /me answered (with a user or 401). */
	ready = $state(false);

	async load() {
		try {
			this.me = await api.get<Me>('/me');
			i18n.set(this.me.user.lang);
		} catch {
			this.me = null;
		} finally {
			this.ready = true;
		}
	}

	async login(email: string, password: string) {
		this.me = await api.post<Me>('/auth/login', { email, password });
		i18n.set(this.me.user.lang);
	}

	async logout() {
		await api.post('/auth/logout').catch(() => {});
		this.me = null;
		await goto('/login');
	}

	get isAdmin() {
		return this.me?.user.is_admin ?? false;
	}
	role(slug: string) {
		return (
			this.me?.memberships.find(
				(m: { workspace: { slug: string }; role: Role }) => m.workspace.slug === slug
			)?.role ?? null
		);
	}
}

export const auth = new Auth();

setUnauthenticatedHandler(() => {
	auth.me = null;
	const here = location.pathname + location.search;
	if (!location.pathname.startsWith('/login')) void goto(`/login?next=${encodeURIComponent(here)}`);
});
