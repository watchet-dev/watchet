import { describe, expect, it } from 'vitest';
import type { ReportSchedule } from '#lib/api/types/reports.js';
import { stoppedBy, type Gone } from './stopped.js';

const schedule = (name: string, more: Partial<ReportSchedule>) =>
	({
		name,
		scope: 'all',
		group_id: null,
		site_ids: null,
		channel_ids: ['chat', 'mail'],
		problem: '',
		...more
	}) as ReportSchedule;

const sites = [
	{ id: 'shop', group_id: null },
	{ id: 'blog', group_id: null },
	{ id: 'client', group_id: 'clients' }
];
const items = [
	schedule('one channel', { channel_ids: ['chat'] }),
	schedule('two channels', {}),
	schedule('group', { scope: 'group', group_id: 'clients' }),
	schedule('two sites', { scope: 'chosen', site_ids: ['shop', 'blog'] }),
	schedule('stopped before', { channel_ids: ['chat'], problem: 'no_sites' })
];

describe('S21-SCH-6 schedules a deletion stops', () => {
	it.each<[string, Gone, string[]]>([
		['the last channel', { channel: 'chat' }, ['one channel']],
		['one channel of two', { channel: 'mail' }, []],
		['the group of a schedule', { group: 'clients' }, ['group']],
		['another group', { group: 'own' }, []],
		['one chosen site of two', { sites: ['shop'] }, []],
		['every chosen site', { sites: ['blog', 'shop'] }, ['two sites']],
		['the only site of a group', { sites: ['client'] }, ['group']],
		[
			'every site',
			{ sites: ['blog', 'shop', 'client'] },
			['one channel', 'two channels', 'group', 'two sites']
		],
		['nothing', {}, []]
	])('%s', (_, gone, want) => {
		expect(stoppedBy(items, gone, sites).map((s) => s.name)).toEqual(want);
	});
});
