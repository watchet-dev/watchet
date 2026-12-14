import { describe, expect, it } from 'vitest';
import { PERMISSIONS } from '#lib/api/types/core.js';
import { PERMISSION_GROUPS, grantedKeys, inviteDefaults, toggle } from './permissions.js';

describe('permissions', () => {
	it('S6-PERM-1 groups cover every key exactly once', () => {
		const grouped = PERMISSION_GROUPS.flatMap((g) => g.keys);
		expect([...grouped].sort()).toEqual([...PERMISSIONS].sort());
	});

	it.each([
		{ keys: [], key: 'sites.manage', on: true, want: ['sites.manage'] },
		{
			keys: ['backups.restore', 'members.remove'],
			key: 'servers.manage',
			on: true,
			want: ['members.remove', 'servers.manage', 'backups.restore']
		},
		{
			keys: ['members.remove', 'sites.manage'],
			key: 'sites.manage',
			on: false,
			want: ['members.remove']
		},
		{ keys: ['sites.manage'], key: 'sites.manage', on: true, want: ['sites.manage'] }
	] as const)(
		'S6-PERM-4 toggle $key to $on keeps the registry order',
		({ keys, key, on, want }) => {
			expect(toggle([...keys], key, on)).toEqual(want);
		}
	);

	it('S6-PERM-5 invite defaults drop backup restore', () => {
		expect(inviteDefaults([...PERMISSIONS])).toEqual(
			PERMISSIONS.filter((k) => k !== 'backups.restore')
		);
		expect(inviteDefaults(['backups.restore'])).toEqual([]);
	});

	it.each([
		{ role: 'developer', keys: ['sites.manage', 'servers.manage'], want: 2 },
		{ role: 'developer', keys: [], want: 0 },
		{ role: 'owner', keys: ['sites.manage'], want: null },
		{ role: 'observer', keys: [], want: null }
	] as const)('counts the keys a $role holds only for a developer', ({ role, keys, want }) => {
		expect(grantedKeys(role, [...keys])).toBe(want);
	});
});
