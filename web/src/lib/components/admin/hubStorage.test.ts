import { describe, expect, it } from 'vitest';
import type { HubMove } from '#lib/api/types/admin.js';
import { hubStorageRows, moveCurrentPercent } from './hubStorage.js';

const current = (o: Partial<NonNullable<HubMove['current']>>): NonNullable<HubMove['current']> => ({
	repo_id: 'r1',
	workspace_slug: 'acme',
	server_name: 'web-1',
	phase: 'copying',
	files_done: 0,
	files_total: 0,
	bytes_done: 0,
	bytes_total: 0,
	...o
});

describe('moveCurrentPercent', () => {
	it.each([
		[
			'bytes lead when the total is known',
			{ bytes_done: 25, bytes_total: 100, files_done: 9, files_total: 10 },
			25
		],
		['files stand in when no bytes are known', { files_done: 3, files_total: 4 }, 75],
		['nothing known reads 0', {}, 0]
	])('S14-UI-1 %s', (_, o, want) => {
		expect(moveCurrentPercent(current(o))).toBe(want);
	});
});

describe('hubStorageRows', () => {
	const bucket = {
		endpoint: 'https://s3.example.com',
		bucket: 'dumps',
		prefix: '',
		region: 'auto',
		versioning: 'Suspended',
		lock_mode: '',
		lock_days: 0
	};

	it('S14-HUB-4 names the error of a bucket that still takes dumps', () => {
		const storage = {
			used_bytes: 0,
			trash_bytes: 0,
			free_bytes: 0,
			total_bytes: 0,
			reserve_bytes: 0,
			hub_bucket: { ...bucket, ok: true, error: 'versioning is off' },
			move: null
		};
		expect(hubStorageRows(storage).map((row) => row.value)).toContain('versioning is off');
	});
});
