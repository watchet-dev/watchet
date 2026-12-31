import { describe, expect, it } from 'vitest';
import type { Site } from '#lib/api/types/sites.js';
import {
	emptyForm,
	formFromSite,
	headerRow,
	MASK,
	shownValue,
	toDraft,
	typedValue,
	validate,
	type SiteForm
} from './form.js';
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
			dns_records: [] as string[],
			conditions: [],
			headers: {},
			timeout_ms: 10_000,
			tags: [],
			muted_until_ms: null
		} as Partial<Site> as Site;
		const f = formFromSite(site);
		expect([f.type, f.host, f.port]).toEqual(['tcp', 'db.example.com', 5432]);
	});

	it('S22-UI-1 sends the records of a DNS check line by line', () => {
		const dns = form({
			type: 'dns',
			host: ' example.com ',
			dns_type: 'MX',
			dns_records: ' 10 mail.example.com \n\n20 backup.example.com\n',
			dns_server: ' ns1.example.com '
		});
		const draft = toDraft(dns);
		expect(draft).toMatchObject({
			type: 'dns',
			host: 'example.com',
			dns_type: 'MX',
			dns_mode: 'exact',
			dns_records: ['10 mail.example.com', '20 backup.example.com'],
			dns_server: 'ns1.example.com'
		});
		expect(Object.keys(draft)).not.toContain('port');
		expect(Object.keys(draft)).not.toContain('url');
		expect(toDraft({ ...dns, dns_mode: 'absent' })).toMatchObject({ dns_records: [] });
	});

	it('S22-UI-1 shows the records of a stored DNS check one per line', () => {
		const site = {
			type: 'dns',
			host: 'example.com',
			dns_type: 'TXT',
			dns_mode: 'contains',
			dns_records: ['v=spf1 -all', '" padded "'],
			dns_server: '',
			conditions: [],
			headers: {},
			timeout_ms: 10_000,
			tags: [],
			muted_until_ms: null
		} as Partial<Site> as Site;
		const f = formFromSite(site);
		expect([f.dns_type, f.dns_mode, f.dns_records]).toEqual([
			'TXT',
			'contains',
			'v=spf1 -all\n" padded "'
		]);
	});
});

describe('header values', () => {
	it('S2-API-3 a stored value left empty after a click is still sent masked', () => {
		const row = headerRow('Authorization', MASK);
		expect(shownValue(row, false)).toBe(MASK);
		expect(shownValue(row, true)).toBe('');
		expect(toDraft(form({ url: 'https://example.com', headers: [row] }))).toMatchObject({
			headers: { Authorization: MASK }
		});
	});

	it('S2-API-3 a stored value typed over and erased comes back masked', () => {
		const row = headerRow('Authorization', MASK);
		row.value = typedValue(row, 'Bearer x');
		expect(shownValue(row, true)).toBe('Bearer x');
		row.value = typedValue(row, '');
		expect(row.value).toBe(MASK);
		expect(shownValue(row, true)).toBe('');
	});

	it('S15-UI-2 keeps a stored value masked with its last characters', () => {
		const row = headerRow('Authorization', '••••c0de');
		expect(shownValue(row, true)).toBe('');
		expect(typedValue(row, '')).toBe('••••c0de');
	});

	it('S2-API-3 a new header may be empty', () => {
		const row = headerRow('X-Empty');
		row.value = typedValue(row, 'x');
		expect(typedValue(row, '')).toBe('');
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

	it('S22-VAL-2 wants 1 to 20 expected records unless none is expected', () => {
		const dns = form({ type: 'dns', host: '_dmarc.example.com', dns_type: 'TXT' });
		expect(validate(dns)).toEqual({ dns_records: 'required' });
		expect(validate({ ...dns, dns_mode: 'absent' })).toEqual({});
		expect(validate({ ...dns, dns_records: 'v=DMARC1; p=none' })).toEqual({});
		expect(validate({ ...dns, dns_records: 'x\n'.repeat(21) })).toEqual({
			dns_records: 'dns_count'
		});
		expect(validate({ ...dns, host: 'https://example.com', dns_records: 'x' })).toEqual({
			host: 'dns_host'
		});
	});
});

describe('siteTarget', () => {
	it.each([
		[
			{ type: 'http', url: 'https://example.com/health', host: '', port: null, dns_type: '' },
			'example.com/health'
		],
		[
			{ type: 'tcp', url: '', host: 'db.example.com', port: 5432, dns_type: '' },
			'db.example.com:5432'
		],
		[{ type: 'tcp', url: '', host: '2001:db8::1', port: 22, dns_type: '' }, '[2001:db8::1]:22'],
		[{ type: 'ping', url: '', host: '192.0.2.10', port: null, dns_type: '' }, '192.0.2.10'],
		[{ type: 'dns', url: '', host: 'example.com', port: null, dns_type: 'MX' }, 'MX example.com']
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
