import { describe, expect, it } from 'vitest';
import type { SSLState, SSLTarget } from '#lib/api/types/ssl.js';
import { countSslByState, filterSsl, isSslFilter } from './list.js';

const target = (host: string, state: SSLState, port = 443, sites: string[] = []): SSLTarget => ({
	id: `${host}:${port}`,
	host,
	port,
	enabled: true,
	auto_created: sites.length > 0,
	muted_until_ms: null,
	group_id: null,
	sites: sites.map((name, i) => ({ id: `s${i}`, name })),
	issuer: null,
	subject: null,
	sans: [],
	serial: null,
	not_before_ms: null,
	not_after_ms: null,
	days_left: null,
	chain_valid: null,
	hostname_ok: null,
	state,
	last_checked_ms: null,
	last_ok_ms: null,
	stale: false,
	error: null,
	check_domain: false,
	warn_days: null,
	domain_on: true,
	domain: '',
	domain_expires_ms: null,
	domain_error: '',
	domain_checked_ms: null,
	domain_state: 'pending',
	domain_days_left: null,
	created: 0,
	updated: 0
});

const items = [
	target('shop.example.com', 'ok', 443, ['Shop']),
	target('mail.example.com', 'expiring'),
	target('legacy.example.org', 'expired', 8443),
	target('db.internal', 'error', 5432, ['Billing'])
];
const hosts = (xs: SSLTarget[]) => xs.map((x) => x.host);

describe('filterSsl', () => {
	it('keeps only the targets in the chosen state', () => {
		expect(hosts(filterSsl(items, 'expiring', ''))).toEqual(['mail.example.com']);
	});

	it('keeps every target for "all"', () => {
		expect(filterSsl(items, 'all', '')).toHaveLength(4);
	});

	it.each([
		['the host, ignoring case', 'SHOP', ['shop.example.com']],
		['a port that is not 443', ':8443', ['legacy.example.org']],
		['the name of a linked site', 'billing', ['db.internal']]
	])('searches %s', (_name, q, want) => {
		expect(hosts(filterSsl(items, 'all', q))).toEqual(want);
	});

	it('applies the state and the search together', () => {
		expect(filterSsl(items, 'ok', 'mail')).toEqual([]);
	});
});

describe('countSslByState', () => {
	it('counts every state and the total', () => {
		expect(countSslByState(items)).toEqual({
			all: 4,
			expired: 1,
			invalid: 0,
			error: 1,
			expiring: 1,
			ok: 1,
			pending: 0
		});
	});
});

describe('isSslFilter', () => {
	it.each([
		['all', true],
		['pending', true],
		['broken', false],
		[null, false]
	])('%s → %s', (v, want) => {
		expect(isSslFilter(v)).toBe(want);
	});
});
