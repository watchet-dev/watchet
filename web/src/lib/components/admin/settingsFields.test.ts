import { describe, expect, it } from 'vitest';
import type { HubSettings } from '#lib/api/types/admin.js';
import { confirmFor, groupFields, type FieldDef } from './settingsFields.js';

const f = (key: string, group?: string) => ({ key, kind: 'number', group }) as FieldDef;

describe('groupFields', () => {
	it.each([
		{ name: 'empty', defs: [], want: [] },
		{ name: 'no groups', defs: [f('a'), f('b')], want: [[undefined, ['a', 'b']]] },
		{
			name: 'runs of the same group',
			defs: [f('a', 'x'), f('b', 'x'), f('c', 'y'), f('d')],
			want: [
				['x', ['a', 'b']],
				['y', ['c']],
				[undefined, ['d']]
			]
		}
	])('$name', ({ defs, want }) => {
		expect(groupFields(defs).map((g) => [g.group, g.defs.map((d) => d.key)])).toEqual(want);
	});
});

describe('confirmFor', () => {
	const current = { self_backup_keep: 7, retention_raw_h: 48, ssl_warn_d: 30 } as HubSettings;
	const cases: { name: string; body: Record<string, string | number>; want?: string }[] = [
		{ name: 'nothing for other settings', body: { ssl_warn_d: 20 } },
		{ name: 'nothing for a raised limit', body: { self_backup_keep: 9, retention_raw_h: 72 } },
		{ name: 'fewer archives', body: { self_backup_keep: 5 }, want: 'settings.retention' },
		{
			name: 'another self-backup schedule',
			body: { self_backup_cron: '0 0 1 1 *' },
			want: 'settings.retention'
		},
		{
			name: 'less history',
			body: { self_backup_keep: 9, retention_raw_h: 24 },
			want: 'settings.retention'
		},
		{
			name: 'addresses cover a lowered limit',
			body: { public_url: 'https://hub.example.com', self_backup_keep: 5 },
			want: 'settings.urls'
		},
		{ name: 'addresses', body: { public_url: 'https://hub.example.com' }, want: 'settings.urls' },
		{ name: 'targets', body: { netcheck_targets: 'dns.example:53' }, want: 'settings.netcheck' },
		{
			name: 'one confirmation for both',
			body: { machine_url: '', netcheck_targets: 'dns.example:53' },
			want: 'settings.netcheck'
		}
	];
	it.each(cases)('S1-NET-5 S0-SET-2 S0-SET-5 $name', ({ body, want }) => {
		expect(confirmFor(body, current)).toBe(want);
	});
});
