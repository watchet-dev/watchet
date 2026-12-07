import { goto } from '$app/navigation';
import { api, setUnauthenticatedHandler } from '#lib/api/http.js';
import type { AccountPatch } from '#lib/api/types/account.js';
import type { Lang, Me, Role, SelfUser } from '#lib/api/types/core.js';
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

	/** PATCH /account; keeps `me.user` in step and applies a new language at once. */
	async updateAccount(patch: AccountPatch) {
		const user = await api.patch<SelfUser>('/account', patch);
		if (this.me) this.me.user = user;
		i18n.set(user.lang);
		return user;
	}

	/** Switches the UI language now and saves it to the account; rolls back if the save fails. */
	async setLang(lang: Lang) {
		const before = i18n.lang;
		i18n.set(lang);
		if (!this.me) return;
		try {
			await this.updateAccount({ lang });
		} catch (e) {
			i18n.set(before);
			throw e;
		}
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
