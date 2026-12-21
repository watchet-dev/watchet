import { describe, expect, it } from 'vitest';
import type { Site } from '#lib/api/types/sites.js';
import { emptyForm, formFromSite, toDraft, validate, type SiteForm } from './form.js';
import { siteTarget } from './format.js';

const form = (patch: Partial<SiteForm>): SiteForm => ({ ...emptyForm(), ...patch });

describe('toDraft', () => {
	it('S11-VAL-3 sends no HTTP fields for TCP and ping', () => {
		const tcp = toDraft(form({ type: 'tcp', host: ' db.example.com ', port: 5432, url: 'x' }));
		expect(tcp).toMatchObject({ type: 'tcp', host: 'db.example.com', port: 5432 });
		expect(Object.keys(tcp)).not.toContain('url');
		expect(Object.keys(tcp)).not.toContain('check_ssl');
		const ping = toDraft(form({ type: 'ping', host: 'router.example.com', port: 22 }));
		expect(ping).toMatchObject({ type: 'ping', host: 'router.example.com' });
		expect(Object.keys(ping)).not.toContain('port');
		expect(Object.keys(ping)).not.toContain('headers');
	});

	it('S11-API-1 names the type of an HTTP draft', () => {
		const http = toDraft(form({ url: ' https://example.com ' }));
		expect(http).toMatchObject({ type: 'http', url: 'https://example.com' });
		expect(Object.keys(http)).not.toContain('host');
	});

	it('S11-UI-1 keeps the type, host and port of a stored check', () => {
		const site = {
			type: 'tcp',
			host: 'db.example.com',
			port: 5432,
			headers: {},
			timeout_ms: 10_000,
			tags: [],
			muted_until_ms: null
		} as Partial<Site> as Site;
		const f = formFromSite(site);
		expect([f.type, f.host, f.port]).toEqual(['tcp', 'db.example.com', 5432]);
	});
});

describe('validate', () => {
	it.each([
		['db.example.com', undefined],
		['bücher.example', undefined],
		['192.0.2.10', undefined],
		['2001:db8::1', undefined],
		['[2001:db8::1]', undefined],
		['', 'required'],
		['https://db.example.com', 'host'],
		['db.example.com:5432', 'host'],
		['db.example.com/path', 'host'],
		['user@db.example.com', 'host'],
		['db example', 'host']
	])('S11-VAL-1 checks the host %s', (host, want) => {
		expect(validate(form({ type: 'ping', host })).host).toBe(want);
	});

	it.each([
		[null, 'port_range'],
		[0, 'port_range'],
		[65536, 'port_range'],
		[1.5, 'port_range'],
		[443, undefined]
	])('S11-VAL-2 checks the TCP port %s', (port, want) => {
		expect(validate(form({ type: 'tcp', host: 'db.example.com', port })).port).toBe(want);
	});

	it('S11-VAL-3 skips the HTTP checks for TCP and ping', () => {
		const e = validate(form({ type: 'ping', host: 'router.example.com', expected_status: 'x' }));
		expect(e).toEqual({});
	});
});

describe('siteTarget', () => {
	it.each([
		[
			{ type: 'http', url: 'https://example.com/health', host: '', port: null },
			'example.com/health'
		],
		[{ type: 'tcp', url: '', host: 'db.example.com', port: 5432 }, 'db.example.com:5432'],
		[{ type: 'tcp', url: '', host: '2001:db8::1', port: 22 }, '[2001:db8::1]:22'],
		[{ type: 'ping', url: '', host: '192.0.2.10', port: null }, '192.0.2.10']
	] as const)('S11-UI-1 shows the target of %o', (site, want) => {
		expect(siteTarget(site)).toBe(want);
	});
});

describe('group', () => {
	it('S17-UI-2 sends the chosen group, and null for no group', () => {
		expect(toDraft(form({ url: 'https://example.com', group_id: 'g1' })).group_id).toBe('g1');
		expect(toDraft(form({ url: 'https://example.com' })).group_id).toBeNull();
	});
});
