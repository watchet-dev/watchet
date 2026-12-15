import { describe, expect, it } from 'vitest';
import { quotaRows } from './limits.js';

const GIB = 1024 ** 3;

describe('quotaRows', () => {
	it('lists the known limits in a fixed order with their usage', () => {
		expect(
			quotaRows(
				{ channels: 10, servers: 10, sites: 20, ssl_targets: 20, error_projects: 5, backup_gb: 20 },
				{ sites: 5, ssl_targets: 2, servers: 9, error_projects: 5, channels: 1, backup_gb: 5 * GIB }
			)
		).toEqual([
			{ key: 'sites', used: 5, limit: 20, pct: 25, bytes: false },
			{ key: 'ssl_targets', used: 2, limit: 20, pct: 10, bytes: false },
			{ key: 'servers', used: 9, limit: 10, pct: 90, bytes: false },
			{ key: 'error_projects', used: 5, limit: 5, pct: 100, bytes: false },
			{ key: 'channels', used: 1, limit: 10, pct: 10, bytes: false },
			{ key: 'backup_gb', used: 5 * GIB, limit: 20 * GIB, pct: 25, bytes: true }
		]);
	});

	it('skips limits of modules the hub has not built in and keys the UI does not know', () => {
		expect(quotaRows({ sites: 20, future_thing: 3 }, { sites: 1, future_thing: 1 })).toEqual([
			{ key: 'sites', used: 1, limit: 20, pct: 5, bytes: false }
		]);
	});

	it('leaves usage empty while it is unknown', () => {
		expect(quotaRows({ channels: 10 }, {})).toEqual([
			{ key: 'channels', used: null, limit: 10, pct: null, bytes: false }
		]);
	});

	it.each([
		[0, 0, 100],
		[0, 1, 100],
		[3, 12, 100]
	])('a limit of %i with %i used is full', (limit, used, pct) => {
		expect(quotaRows({ servers: limit }, { servers: used })[0].pct).toBe(pct);
	});
});
