import { describe, expect, it } from 'vitest';
import { onceBody, slaPath } from './api.js';
import { allSites, emptySchedule, scopeFromLink, scopeQuery, toDraft, validate } from './form.js';

const base = () => ({ ...emptySchedule('UTC', 'en'), name: 'Monthly', channel_ids: ['c'] });

describe('schedule form', () => {
	it('S21-SCH-1 wants a name, a channel and the sites of its choice', () => {
		expect(validate(base())).toEqual({});
		expect(validate({ ...base(), name: ' ', channel_ids: [] })).toEqual({
			name: 'required',
			channel_ids: 'required'
		});
		expect(validate({ ...base(), scope: 'group' })).toEqual({ group_id: 'required' });
		expect(validate({ ...base(), scope: 'chosen' })).toEqual({ site_ids: 'required' });
		const channel_ids = Array.from({ length: 11 }, (_, i) => String(i));
		expect(validate({ ...base(), channel_ids })).toEqual({ channel_ids: 'too_many' });
	});

	it('S21-SCH-1 sends only the sites of its choice', () => {
		const f = { ...base(), group_id: 'g', site_ids: ['s'], hour: '7' };
		expect(toDraft(f)).toMatchObject({ scope: 'all', group_id: null, site_ids: null, hour: 7 });
		expect(toDraft({ ...f, scope: 'group' })).toMatchObject({ group_id: 'g', site_ids: null });
		expect(toDraft({ ...f, scope: 'chosen' })).toMatchObject({ group_id: null, site_ids: ['s'] });
	});
});

describe('slaPath', () => {
	it('S21-REP-2 asks for the CSV of the same sites and days', () => {
		const query = { from: '2026-01-01', to: '2026-01-31', time_zone: 'Europe/Berlin' };
		const f = { scope: 'chosen' as const, group_id: 'g', site_ids: ['a', 'b'] };
		expect(slaPath('acme', { ...query, ...scopeQuery(f) }, '.csv')).toBe(
			'/w/acme/reports/sla.csv?from=2026-01-01&to=2026-01-31&time_zone=Europe%2FBerlin&sites=a%2Cb'
		);
		expect(slaPath('acme', { ...query, ...scopeQuery({ ...f, scope: 'group' }) })).toContain(
			'&group=g'
		);
		expect(slaPath('acme', { ...query, ...scopeQuery({ ...f, scope: 'all' }) })).not.toMatch(
			/group|sites/
		);
	});
});

describe('a report sent once', () => {
	it('S21-SCH-5 sends the sites and days the page shows', () => {
		const days = { from: '2025-12-01', to: '2025-12-31', time_zone: 'UTC' };
		const delivery = { form: 'full' as const, lang: 'en' as const, channel_ids: ['c'] };
		expect(onceBody(days, delivery)).toMatchObject({ ...days, ...delivery, scope: 'all' });
		expect(onceBody({ ...days, group: 'g' }, delivery)).toMatchObject({
			scope: 'group',
			group_id: 'g'
		});
		expect(onceBody({ ...days, sites: ['a'] }, delivery)).toMatchObject({
			scope: 'chosen',
			site_ids: ['a']
		});
	});

	it('S21-SCH-5 opens the same sites from the link of its message', () => {
		const of = (query: string) => scopeFromLink(new URLSearchParams(query));
		expect(of('sites=a,b')).toEqual({ scope: 'chosen', group_id: '', site_ids: ['a', 'b'] });
		expect(of('group=g')).toEqual({ scope: 'group', group_id: 'g', site_ids: [] });
		expect(of('')).toEqual(allSites());
	});
});
