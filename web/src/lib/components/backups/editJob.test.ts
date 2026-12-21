import { describe, expect, it } from 'vitest';
import type { Job } from '#lib/api/types/backups.js';
import { formOf, patchOf, validate } from './editJob.js';

const job = (timeout_s: number): Job => ({
	id: 'j1',
	server_id: 's1',
	server_name: 'web-1',
	time_zone: 'UTC',
	label: null,
	source: {
		id: 'src',
		name: 'app',
		type: 'postgres',
		docker: '',
		database: 'app',
		present: true,
		error: ''
	},
	enabled: true,
	schedule: '0 3 * * *',
	next_run_ms: null,
	retention: { last: 7, daily: 0, weekly: 0, monthly: 0 },
	retention_pending: null,
	retention_effective_ms: null,
	timeout_s,
	last_status: '',
	last_run_ms: null,
	last_success_ms: null,
	last_size_bytes: null,
	missed_since_ms: null,
	snapshot_count: 0,
	active_run_id: null,
	shrink_alert: true
});

describe('job edit form', () => {
	it('S5-VAL-1 keeps a timeout that is not whole minutes when another field changes', () => {
		const j = job(90);
		const f = formOf(j);
		f.schedule = '0 4 * * *';
		expect(patchOf(j, f)).toEqual({ schedule: '0 4 * * *' });
	});

	it('S5-VAL-1 sends the timeout in seconds as entered', () => {
		const j = job(3600);
		const f = formOf(j);
		f.timeoutS = 3630;
		expect(patchOf(j, f)).toEqual({ timeout_s: 3630 });
	});

	it('S14-SHR-1 starts from the job and sends shrink_alert only when switched', () => {
		const j = job(3600);
		const f = formOf(j);
		expect(f.shrinkAlert).toBe(true);
		expect(patchOf(j, f)).toEqual({});
		f.shrinkAlert = false;
		expect(patchOf(j, f)).toEqual({ shrink_alert: false });
	});

	it.each([
		[59, true],
		[60, false],
		[90, false],
		[21600, false],
		[21601, true],
		[90.5, true]
	])('S5-VAL-1 timeout of %s s is refused: %s', (timeoutS, refused) => {
		const f = { ...formOf(job(3600)), timeoutS };
		expect(!!validate(f).timeout_s).toBe(refused);
	});
});
