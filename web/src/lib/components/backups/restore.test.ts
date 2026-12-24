import { describe, expect, it } from 'vitest';
import type { Snapshot } from '#lib/api/types/backups.js';
import { dbCommand, defaultAsOf } from './restore.js';

const snap = (present: boolean, received_ms: number): Snapshot => ({
	repo_id: 'r1',
	snapshot_id: 'abc',
	short_id: 'abc',
	source_name: 'app',
	job_id: 'j1',
	file_name: 'app.dump',
	time_ms: received_ms - 5_000,
	received_ms,
	size_bytes: 10,
	present
});

describe('dbCommand', () => {
	it.each(['bash', 'powershell'] as const)(
		'removes the old side files of a SQLite database before the copy (%s)',
		(shell) => {
			const [remove, copy, ...rest] = dbCommand(shell, 'sqlite', 'app.sqlite').split('\n');
			for (const suffix of ['-wal', '-shm', '-journal']) expect(remove).toContain(`<path>${suffix}`);
			expect(copy).toContain('app.sqlite <path>');
			expect(rest).toEqual([]);
		}
	);
});

describe('defaultAsOf', () => {
	it.each([
		['a present snapshot reads the live repository', snap(true, 1_700_000_030_000), null],
		[
			'a missing one: the next whole minute after the hub got it',
			snap(false, 1_700_000_030_000),
			1_700_000_040_000
		],
		['a missing one received on a whole minute', snap(false, 1_700_000_040_000), 1_700_000_040_000]
	])('%s', (_name, s, want) => {
		expect(defaultAsOf(s)).toBe(want);
	});
});
