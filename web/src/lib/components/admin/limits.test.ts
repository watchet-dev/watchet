import { describe, expect, it } from 'vitest';
import type { Workspace, WorkspaceLimits } from '#lib/api/types/admin.js';
import { draftOfLimits, invalidLimits, limitNames, limitsPatch, unknownPrivate } from './limits.js';

const current: WorkspaceLimits = {
	workspace_id: 'w1',
	allow_private_targets: false,
	allow_hub_storage: false,
	limits: { sites: 20, channels: 10, backup_gb: 20, future_thing: 3, servers: 10 }
};

describe('workspace limits form', () => {
	it('lists the known quotas in a fixed order and unknown ones after them', () => {
		expect(limitNames(current)).toEqual([
			'sites',
			'servers',
			'channels',
			'backup_gb',
			'future_thing'
		]);
	});

	it('sends nothing when nothing changed', () => {
		expect(limitsPatch(current, draftOfLimits(current))).toEqual({});
	});

	it('sends only the changed limits and the private-targets switch when it changed', () => {
		const d = draftOfLimits(current);
		d.limits.sites = ' 35 ';
		d.limits.backup_gb = '0';
		d.allow_private_targets = true;
		expect(limitsPatch(current, d)).toEqual({
			limits: { sites: 35, backup_gb: 0 },
			allow_private_targets: true
		});
	});

	it('S14-UI-1 sends the hub-storage switch only when it changed', () => {
		const d = draftOfLimits(current);
		expect(d.allow_hub_storage).toBe(false);
		d.allow_hub_storage = true;
		expect(limitsPatch(current, d)).toEqual({ allow_hub_storage: true });
	});

	it('rejects empty, fractional and out-of-range values', () => {
		const d = draftOfLimits(current);
		d.limits.sites = '';
		d.limits.channels = '2.5';
		d.limits.servers = '1001';
		d.limits.backup_gb = '-1';
		d.limits.future_thing = '1000';
		expect(invalidLimits(d)).toEqual(['backup_gb', 'channels', 'servers', 'sites']);
	});

	it('S21-PG-2 takes at most 10 status pages', () => {
		const of = (status_pages: number) => ({ ...current, limits: { status_pages } });
		expect(invalidLimits(draftOfLimits(of(10)))).toEqual([]);
		expect(invalidLimits(draftOfLimits(of(11)))).toEqual(['status_pages']);
	});

	it('asks for the private-targets flag of live workspaces it does not know yet', () => {
		const ws = (id: string, status: Workspace['status']) => ({ id, status });
		expect(
			unknownPrivate(
				[ws('a', 'active'), ws('b', 'suspended'), ws('c', 'deleted'), ws('d', 'active')],
				{ a: true }
			)
		).toEqual(['b', 'd']);
		expect(unknownPrivate([], {})).toEqual([]);
	});
});
