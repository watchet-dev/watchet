import { goto } from '$app/navigation';
import { api, setTotpRequiredHandler, setUnauthenticatedHandler } from '#lib/api/http.js';
import type { AccountPatch, LoginChallenge } from '#lib/api/types/account.js';
import type {
	JoinAccept,
	Lang,
	Me,
	NavLayout,
	Permission,
	Role,
	SelfUser
} from '#lib/api/types/core.js';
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

	/** Signs in; an account with TOTP on gets the ticket of the code step instead (S18-LOG-1). */
	async login(email: string, password: string): Promise<LoginChallenge | null> {
		const r = await api.post<Me | LoginChallenge>('/auth/login', { email, password });
		if ('totp_required' in r) return r;
		this.me = r;
		i18n.set(r.user.lang);
		return null;
	}

	/** The code step: an authenticator or recovery code for the ticket (S18-LOG-2). */
	async loginCode(ticket: string, code: string) {
		this.me = await api.post<Me>('/auth/login/totp', { ticket, code });
		i18n.set(this.me.user.lang);
	}

	/** Accepts an invite (S0-INV-5, S0-INV-6); signed out, it also creates the account and signs in. */
	async join(body: JoinAccept) {
		this.me = await api.post<Me>('/join/accept', body);
		i18n.set(this.me.user.lang);
	}

	async logout(to = '/login') {
		await api.post('/auth/logout').catch(() => {});
		this.me = null;
		await goto(to);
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

	/** Saves the sidebar menu. Only that field of `me` changes, so a half-filled profile form keeps its text. */
	async setNav(nav: NavLayout) {
		const user = await api.patch<SelfUser>('/account', { nav } satisfies AccountPatch);
		if (this.me) this.me.user.nav = user.nav;
	}

	get isAdmin() {
		return this.me?.user.is_admin ?? false;
	}
	role(slug: string): Role | null {
		return this.me?.memberships.find((m) => m.workspace.slug === slug)?.role ?? null;
	}
	/** The user's effective permission keys in a workspace; the hub enforces them anyway (S6-PERM-3). */
	permissions(slug: string): Permission[] {
		return this.me?.memberships.find((m) => m.workspace.slug === slug)?.permissions ?? [];
	}
	can(slug: string, key: Permission): boolean {
		return this.permissions(slug).includes(key);
	}
	/** Owner or developer: what every developer may do without a key, such as acknowledging an incident. */
	isDeveloper(slug: string): boolean {
		const role = this.role(slug);
		return role === 'owner' || role === 'developer';
	}
}

export const auth = new Auth();

// A workspace now requires two-factor sign-in: /me again carries `totp_required`, and the layout shows the
// setup screen instead of the workspace page. One reload at a time.
let reloading = false;
setTotpRequiredHandler(() => {
	if (reloading) return;
	reloading = true;
	void auth.load().finally(() => (reloading = false));
});

setUnauthenticatedHandler(() => {
	auth.me = null;
	const here = location.pathname + location.search;
	// Public pages answer 401 themselves: /login, and /invite for a signed-out visitor.
	const isPublic = ['/login', '/invite'].some((p) => location.pathname.startsWith(p));
	if (!isPublic) void goto(`/login?next=${encodeURIComponent(here)}`);
});
