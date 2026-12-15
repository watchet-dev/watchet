import { describe, expect, it } from 'vitest';
import type { SitesTile, SSLTile } from '#lib/api/types/overview.js';
import { sitesExtra, sitesHeadline, sslParts } from './sites.js';
import { sitesState } from './summary.js';

const sites = (c: Partial<SitesTile>): SitesTile => ({
	total: 0,
	up: 0,
	down: 0,
	degraded: 0,
	unknown: 0,
	paused: 0,
	rows: [],
	...c
});
const ssl = (c: Partial<SSLTile>): SSLTile => ({
	total: 0,
	pending: 0,
	ok: 0,
	expiring: 0,
	expired: 0,
	invalid: 0,
	error: 0,
	...c
});

describe('sitesHeadline', () => {
	it.each([
		['no sites', sites({}), { key: 'none', params: {} }],
		['every site up', sites({ total: 3, up: 3 }), { key: 'all', params: { n: 3 } }],
		[
			'down and degraded sites',
			sites({ total: 4, up: 2, down: 1, degraded: 1 }),
			{ key: 'mixed', params: { down: 2, up: 2 } }
		],
		[
			'paused or pending sites besides the up ones',
			sites({ total: 4, up: 2, paused: 1, unknown: 1 }),
			{ key: 'some', params: { up: 2, total: 4 } }
		]
	])('%s', (_name, s, want) => {
		expect(sitesHeadline(s)).toEqual(want);
	});
});

describe('sitesExtra', () => {
	it('names the paused and the pending sites', () => {
		expect(sitesExtra(sites({ total: 5, up: 2, paused: 2, unknown: 1 }))).toEqual([
			{ key: 'paused', n: 2 },
			{ key: 'unknown', n: 1 }
		]);
	});

	it('is empty when no site is paused or pending', () => {
		expect(sitesExtra(sites({ total: 2, up: 2 }))).toEqual([]);
	});
});

describe('sslParts', () => {
	it('counts every state on its own, worst first', () => {
		expect(
			sslParts(ssl({ total: 9, ok: 2, pending: 1, expiring: 1, expired: 2, invalid: 1, error: 2 }))
		).toEqual([
			{ key: 'expired', n: 2, tone: 'danger' },
			{ key: 'invalid', n: 1, tone: 'danger' },
			{ key: 'error', n: 2, tone: 'warning' },
			{ key: 'expiring', n: 1, tone: 'warning' },
			{ key: 'pending', n: 1, tone: 'neutral' },
			{ key: 'ok', n: 2, tone: 'success' }
		]);
	});

	it('shows only the valid count when every certificate is valid', () => {
		expect(sslParts(ssl({ total: 3, ok: 3 }))).toEqual([{ key: 'ok', n: 3, tone: 'success' }]);
	});
});

describe('sitesState', () => {
	it('treats an unreachable certificate as attention, not as a problem', () => {
		expect(sitesState(sites({ total: 1, up: 1 }), ssl({ total: 1, error: 1 }))).toBe('attention');
	});

	it('treats an expired or invalid certificate as a problem', () => {
		expect(sitesState(sites({ total: 1, up: 1 }), ssl({ total: 1, invalid: 1 }))).toBe('problem');
	});
});
