import { goto } from '$app/navigation';
import {
	ApiError,
	api,
	newSession,
	setTotpRequiredHandler,
	setUnauthenticatedHandler
} from '#lib/api/http.js';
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

/** Between tries of a /me that gave no answer. */
const RELOAD_MS = 15_000;

class Auth {
	me = $state<Me | null>(null);
	/** true once it is known who is signed in: /me answered (with a user or 401), or someone signed in. */
	ready = $state(false);
	/** Why the last /me gave no answer; only a 401 means signed out, so `me` stays as it was. */
	error = $state<unknown>(null);
	/** A sign-out is on its way to its own page: the app layout sends nobody to /login?next= meanwhile. */
	leaving = $state(false);
	#again: ReturnType<typeof setTimeout> | undefined;
	/** Counts reads of /me, sign-ins and sign-outs: only the answer to the last of them counts. */
	#read = 0;
	/** Counts saves of the account: a /me sent before one may answer with the values before it. */
	#saves = 0;

	#enter(me: Me) {
		clearTimeout(this.#again);
		this.me = me;
		this.ready = true;
		this.error = null;
		i18n.set(me.user.lang);
	}

	#signedIn(me: Me) {
		newSession();
		this.#read++;
		this.#enter(me);
	}

	/** Reads /me. Without an answer it asks again later: a caller reloads it to see a change it has just made. */
	async load() {
		clearTimeout(this.#again);
		const read = ++this.#read;
		try {
			let me: Me;
			let saves: number;
			do {
				saves = this.#saves;
				me = await api.get<Me>('/me');
				if (read !== this.#read) return;
			} while (saves !== this.#saves);
			this.#enter(me);
		} catch (e) {
			if (read !== this.#read) return;
			if (e instanceof ApiError && e.status === 401) {
				this.me = null;
				this.ready = true;
				this.error = null;
			} else {
				this.error = e;
				this.#again = setTimeout(() => void this.load(), RELOAD_MS);
			}
		}
	}

	/** Signs in; an account with TOTP on gets the ticket of the code step instead (S18-LOG-1). */
	async login(email: string, password: string): Promise<LoginChallenge | null> {
		const r = await api.post<Me | LoginChallenge>('/auth/login', { email, password });
		if ('totp_required' in r) return r;
		this.#signedIn(r);
		return null;
	}

	/** The code step: an authenticator or recovery code for the ticket (S18-LOG-2). */
	async loginCode(ticket: string, code: string) {
		const me = await api.post<Me>('/auth/login/totp', { ticket, code });
		this.#signedIn(me);
	}

	/** Accepts an invite (S0-INV-5, S0-INV-6); signed out, it also creates the account and signs in. */
	async join(body: JoinAccept) {
		const me = await api.post<Me>('/join/accept', body);
		this.#signedIn(me);
	}

	/** Ends the session. Throws, still signed in, when the hub did not end it: the cookie would open the account again. */
	async logout(to = '/login') {
		this.leaving = true;
		try {
			await api.post('/auth/logout');
		} catch (e) {
			if (!(e instanceof ApiError && e.status === 401)) {
				this.leaving = false;
				throw e;
			}
		}
		await this.leave(to);
	}

	/** Forgets the user after the session ended and opens `to`, without the page they were on as `next`. */
	async leave(to = '/login') {
		this.leaving = true;
		clearTimeout(this.#again);
		newSession();
		this.#read++;
		this.me = null;
		try {
			await goto(to);
		} finally {
			this.leaving = false;
		}
	}

	/** PATCH /account; keeps `me.user` in step and applies a new language at once. */
	async updateAccount(patch: AccountPatch) {
		const user = await api.patch<SelfUser>('/account', patch);
		this.#saves++;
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
			await api.patch<SelfUser>('/account', { lang } satisfies AccountPatch);
			this.#saves++;
			i18n.set(lang);
			// Only that field, as in `setNav`: a half-filled profile form keeps its text.
			if (this.me) this.me.user.lang = lang;
		} catch (e) {
			i18n.set(before);
			throw e;
		}
	}

	/** Saves the sidebar menu. Only that field of `me` changes, so a half-filled profile form keeps its text. */
	async setNav(nav: NavLayout) {
		const user = await api.patch<SelfUser>('/account', { nav } satisfies AccountPatch);
		this.#saves++;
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
	if (auth.leaving) return;
	const here = location.pathname + location.search;
	// Public pages answer 401 themselves: /login, and /invite for a signed-out visitor.
	const isPublic = ['/login', '/invite'].some((p) => location.pathname.startsWith(p));
	if (!isPublic) void goto(`/login?next=${encodeURIComponent(here)}`);
});
