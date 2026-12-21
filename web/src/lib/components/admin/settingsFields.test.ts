import { describe, expect, it } from 'vitest';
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
	const cases: { name: string; body: Record<string, string | number>; want?: string }[] = [
		{ name: 'nothing for other settings', body: { self_backup_keep: 5 } },
		{ name: 'addresses', body: { public_url: 'https://hub.example.com' }, want: 'settings.urls' },
		{ name: 'targets', body: { netcheck_targets: 'dns.example:53' }, want: 'settings.netcheck' },
		{
			name: 'one confirmation for both',
			body: { machine_url: '', netcheck_targets: 'dns.example:53' },
			want: 'settings.netcheck'
		}
	];
	it.each(cases)('S1-NET-5 S0-SET-2 $name', ({ body, want }) => {
		expect(confirmFor(body)).toBe(want);
	});
});
