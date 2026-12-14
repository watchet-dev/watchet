// Filtering of the SSL list. Like the Sites list it is loaded whole (quota 20 by default) and
// filtered here, so the counts per state come from the same load.
import type { SSLState, SSLTarget } from '#lib/api/types/ssl.js';

export type SslFilter = SSLState | 'all';
/** The API's six states (`GET ssl?state=`), worst first. */
export const SSL_FILTERS: SslFilter[] = [
	'all',
	'expired',
	'invalid',
	'error',
	'expiring',
	'ok',
	'pending'
];

export const isSslFilter = (v: string | null): v is SslFilter =>
	v != null && (SSL_FILTERS as string[]).includes(v);

/** State equals; `q` is a case-insensitive substring of `host:port` or of a linked site's name. */
export function filterSsl(items: SSLTarget[], state: SslFilter, q: string): SSLTarget[] {
	const needle = q.trim().toLowerCase();
	return items.filter(
		(x) =>
			(state === 'all' || x.state === state) &&
			(!needle ||
				`${x.host}:${x.port}`.toLowerCase().includes(needle) ||
				x.sites.some((s) => s.name.toLowerCase().includes(needle)))
	);
}

export function countSslByState(items: SSLTarget[]): Record<SslFilter, number> {
	const c: Record<SslFilter, number> = {
		all: items.length,
		expired: 0,
		invalid: 0,
		error: 0,
		expiring: 0,
		ok: 0,
		pending: 0
	};
	for (const x of items) c[x.state]++;
	return c;
}
