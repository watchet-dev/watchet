// The one way the SPA talks to the hub. Contract: docs/spec/impl/stage-0/03-api.md ("Conventions",
// "Error codes"). Same origin only: the session cookie travels by itself, CSRF is checked by the hub
// from Sec-Fetch-Site/Origin (S0-HTTP-3), so no token header is needed.

import { parseExact } from './exact.js';

export const API = '/api/watchet';

export type FieldError = { code: string; message: string };

/** Every non-2xx answer under /api/ (S0-HTTP-8). `status` 0 means the network failed. */
export class ApiError extends Error {
	constructor(
		public status: number,
		public code: string,
		message: string,
		public fields: Record<string, FieldError> = {},
		public requestId = '',
		public retryAfter = 0
	) {
		super(message);
	}
	get isNetwork() {
		return this.status === 0;
	}
}

export type Page<T> = { items: T[]; next_cursor: string | null };

type Options = {
	/** JSON body; sent with Content-Type: application/json (S0-HTTP-4). */
	body?: unknown;
	/** Query parameters; undefined and null values are dropped. */
	query?: Record<string, string | number | boolean | null | undefined>;
	/** Confirm token from `confirm()`, sent as X-Watchet-Confirm (04-security.md, "Confirm tokens"). */
	confirm?: string;
	signal?: AbortSignal;
	/** Keeps the digits of integers past 2^53 in the answer (`parseExact`). */
	exact?: boolean;
};

/** Called on any 401 except from the sign-in route; the auth store sets it to send the user to /login. */
let onUnauthenticated: (() => void) | null = null;
export function setUnauthenticatedHandler(fn: () => void) {
	onUnauthenticated = fn;
}

/** Counts sign-ins and sign-outs: a 401 to a request sent before one says nothing about the user after it. */
let session = 0;
export const newSession = () => void session++;

/** Called on a 403 `totp_required`: a workspace started requiring two-factor sign-in (S18-WS-2). */
let onTotpRequired: (() => void) | null = null;
export function setTotpRequiredHandler(fn: () => void) {
	onTotpRequired = fn;
}

export async function request<T>(method: string, path: string, opts: Options = {}): Promise<T> {
	const asked = session;
	let url = API + path;
	if (opts.query) {
		const q = new URLSearchParams();
		for (const [k, v] of Object.entries(opts.query)) if (v != null) q.set(k, String(v));
		const s = q.toString();
		if (s) url += (url.includes('?') ? '&' : '?') + s;
	}
	const headers: Record<string, string> = { Accept: 'application/json' };
	if (opts.body !== undefined) headers['Content-Type'] = 'application/json';
	if (opts.confirm) headers['X-Watchet-Confirm'] = opts.confirm;

	let res: Response;
	try {
		res = await fetch(url, {
			method,
			headers,
			body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
			credentials: 'same-origin',
			signal: opts.signal
		});
	} catch (e) {
		if (e instanceof DOMException && e.name === 'AbortError') throw e;
		throw new ApiError(0, 'network', 'Network error');
	}

	if (res.status === 204) return undefined as T;
	let data: unknown = null;
	try {
		data = await (opts.exact ? res.text().then(parseExact) : res.json());
	} catch (e) {
		if (opts.signal?.aborted) throw e;
		// The hub always sends JSON here, so the answer was cut off or is not the hub's (a proxy, a captive portal).
		if (res.ok) throw new ApiError(0, 'network', 'Unreadable answer');
	}
	if (res.ok) return data as T;

	const b = (data ?? {}) as {
		code?: string;
		message?: string;
		fields?: Record<string, FieldError>;
		request_id?: string;
	};
	const err = new ApiError(
		res.status,
		b.code ?? 'internal',
		b.message ?? res.statusText,
		b.fields ?? {},
		b.request_id ?? res.headers.get('X-Request-Id') ?? '',
		Number(res.headers.get('Retry-After') ?? 0)
	);
	if (res.status === 401 && asked === session && !path.startsWith('/auth/login'))
		onUnauthenticated?.();
	if (res.status === 403 && err.code === 'totp_required') onTotpRequired?.();
	throw err;
}

export const api = {
	get: <T>(path: string, opts?: Omit<Options, 'body'>) => request<T>('GET', path, opts),
	post: <T>(path: string, body?: unknown, opts?: Omit<Options, 'body'>) =>
		request<T>('POST', path, { ...opts, body }),
	patch: <T>(path: string, body?: unknown, opts?: Omit<Options, 'body'>) =>
		request<T>('PATCH', path, { ...opts, body }),
	put: <T>(path: string, body?: unknown, opts?: Omit<Options, 'body'>) =>
		request<T>('PUT', path, { ...opts, body }),
	del: <T = void>(path: string, opts?: Omit<Options, 'body'>) => request<T>('DELETE', path, opts)
};

/** Path prefix of a workspace's routes: `ws('acme', '/sites')` → `/w/acme/sites`. */
export const ws = (slug: string, path = '') => `/w/${encodeURIComponent(slug)}${path}`;

/**
 * Asks the hub for a confirm token (the user re-enters the password), for routes whose action needs
 * one (route catalog "Confirm" column). Pass the result as `opts.confirm` of the real request. A user
 * with TOTP on also gives an authenticator code for the actions of S18-CNF-1.
 */
export async function confirm(password: string, action: string, target: string, code = '') {
	const r = await api.post<{ confirm_token: string; expires_ms: number }>('/auth/confirm', {
		password,
		action,
		target,
		...(code ? { code } : {})
	});
	return r.confirm_token;
}

/**
 * Reads every page of a list route (S0-HTTP-16), 50 items a page. Use only for short lists that are
 * searched or filtered in the browser. `query.limit` overrides the page size.
 */
export async function all<T>(
	path: string,
	query: Options['query'] = {},
	signal?: AbortSignal
): Promise<T[]> {
	const out: T[] = [];
	let cursor: string | null = null;
	do {
		const p: Page<T> = await api.get<Page<T>>(path, {
			query: { limit: 50, ...query, cursor },
			signal
		});
		out.push(...p.items);
		cursor = p.next_cursor;
	} while (cursor);
	return out;
}
