// What the overview's Sites card says: the headline, the paused and pending counts, and the SSL
// line with one count per certificate state (S2-DSH-1, S2-DSH-2).
import type { SitesTile, SSLTile } from '#lib/api/types/overview.js';
import type { Tone } from '#lib/components/common/styles.js';

export type Headline =
	| { key: 'none'; params: Record<string, never> }
	| { key: 'all'; params: { n: number } }
	| { key: 'mixed'; params: { down: number; up: number } }
	| { key: 'some'; params: { up: number; total: number } };

export function sitesHeadline(s: SitesTile): Headline {
	if (s.total === 0) return { key: 'none', params: {} };
	if (s.down || s.degraded)
		return { key: 'mixed', params: { down: s.down + s.degraded, up: s.up } };
	if (s.up === s.total) return { key: 'all', params: { n: s.up } };
	return { key: 'some', params: { up: s.up, total: s.total } };
}

/** Sites that are neither up nor failing: paused, and pending their first check. */
export function sitesExtra(s: SitesTile): { key: 'paused' | 'unknown'; n: number }[] {
	return (['paused', 'unknown'] as const).filter((k) => s[k] > 0).map((k) => ({ key: k, n: s[k] }));
}

export type SslPart = {
	key: 'expired' | 'invalid' | 'error' | 'expiring' | 'pending' | 'ok';
	n: number;
	tone: Tone;
};

const SSL_ORDER: [SslPart['key'], Tone][] = [
	['expired', 'danger'],
	['invalid', 'danger'],
	['error', 'warning'],
	['expiring', 'warning'],
	['pending', 'neutral'],
	['ok', 'success']
];

/** Non-zero counts of the enabled certificates, worst first; the first part's tone is the line's. */
export function sslParts(ssl: SSLTile): SslPart[] {
	return SSL_ORDER.filter(([k]) => ssl[k] > 0).map(([key, tone]) => ({ key, n: ssl[key], tone }));
}
