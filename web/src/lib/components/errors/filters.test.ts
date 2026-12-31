import { describe, expect, it } from 'vitest';
import { filtersFromQuery, filtersUrl } from './filters.js';

describe('filtersFromQuery', () => {
	it('reads every filter of the issue table from the URL', () => {
		const q = new URLSearchParams(
			'status=all&project=p1&level=fatal&environment=prod&release=shop%401.2&q=boom'
		);
		expect(filtersFromQuery(q)).toEqual({
			status: 'all',
			project: 'p1',
			level: 'fatal',
			environment: 'prod',
			release: 'shop@1.2',
			q: 'boom'
		});
	});

	it('falls back to unresolved and drops values the hub would reject', () => {
		const q = new URLSearchParams('status=done&level=loud&environment=&q=');
		expect(filtersFromQuery(q)).toEqual({
			status: 'unresolved',
			project: undefined,
			level: undefined,
			environment: undefined,
			release: undefined,
			q: undefined
		});
	});
});

describe('filtersUrl', () => {
	it('writes the set filters and keeps other parameters', () => {
		const url = new URL('https://hub.test/w/acme/errors/p1?tab=issues&level=info');
		const out = filtersUrl(url, { status: 'resolved', environment: 'staging', q: ' timeout ' });
		expect(out.pathname).toBe('/w/acme/errors/p1');
		expect(Object.fromEntries(out.searchParams)).toEqual({
			tab: 'issues',
			status: 'resolved',
			environment: 'staging',
			q: 'timeout'
		});
	});

	it('leaves the default status and empty filters out of the URL', () => {
		const url = new URL('https://hub.test/w/acme/errors?status=all&project=p1&q=x');
		expect(filtersUrl(url, { status: 'unresolved', project: '', q: '  ' }).search).toBe('');
	});

	it('round-trips through filtersFromQuery', () => {
		const f = {
			status: 'ignored' as const,
			project: 'p2',
			level: 'warning',
			environment: 'prod',
			release: 'shop@1.2+build 7\n',
			q: 'x'
		};
		const url = filtersUrl(new URL('https://hub.test/w/acme/errors'), f);
		expect(filtersFromQuery(url.searchParams)).toEqual(f);
	});
});
