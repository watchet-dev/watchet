import { describe, expect, it } from 'vitest';
import type { Job, JobStatus } from '#lib/api/types/backups.js';
import type { Group } from './data.js';
import { countByStatus, filterGroups, isJobFilter } from './filters.js';

const job = (
	id: string,
	server: string,
	o: { enabled?: boolean; status?: JobStatus; missed?: boolean } = {}
): Job => ({
	id,
	server_id: server,
	server_name: server,
	time_zone: 'UTC',
	label: null,
	source: {
		id: `s-${id}`,
		name: id,
		type: 'postgres',
		docker: '',
		database: id,
		present: true,
		error: ''
	},
	enabled: o.enabled ?? true,
	schedule: '0 3 * * *',
	next_run_ms: null,
	retention: { last: 7, daily: 0, weekly: 0, monthly: 0 },
	retention_pending: null,
	retention_effective_ms: null,
	timeout_s: 3600,
	last_status: o.status ?? 'success',
	last_run_ms: null,
	last_success_ms: null,
	last_size_bytes: null,
	missed_since_ms: o.missed ? 1 : null,
	snapshot_count: 0,
	active_run_id: null,
	shrink_alert: true
});

const group = (serverId: string, jobs: Job[]): Group => ({
	serverId,
	serverName: serverId,
	live: true,
	repo: null,
	jobs
});

const groups = [
	group('a', [
		job('ok', 'a'),
		job('off', 'a', { enabled: false }),
		job('bad', 'a', { status: 'failed' }),
		job('unknown', 'a', { status: 'outcome_unknown' })
	]),
	group('b', [job('late', 'b', { missed: true })]),
	group('c', [])
];
const ids = (gs: Group[]) => gs.map((g) => `${g.serverId}:${g.jobs.map((j) => j.id).join(',')}`);

describe('job filters', () => {
	it('S5-VAL-2 accepts only the statuses the jobs route accepts', () => {
		expect(['all', 'enabled', 'disabled', 'failed', 'missed'].every(isJobFilter)).toBe(true);
		expect(isJobFilter('running')).toBe(false);
		expect(isJobFilter(null)).toBe(false);
	});

	it.each([
		['all', '', ['a:ok,off,bad,unknown', 'b:late', 'c:']],
		['enabled', '', ['a:ok,bad,unknown', 'b:late']],
		['disabled', '', ['a:off']],
		['failed', '', ['a:bad,unknown']],
		['missed', '', ['b:late']],
		['all', 'b', ['b:late']],
		['all', 'c', ['c:']],
		['failed', 'b', []]
	] as const)(
		'S5-VAL-2 status %s, server "%s" keeps the matching jobs and their servers',
		(status, server, want) => {
			expect(ids(filterGroups(groups, status, server))).toEqual(want);
		}
	);

	it('S5-VAL-2 counts jobs per status within the chosen server', () => {
		expect(countByStatus(groups, '')).toEqual({
			all: 5,
			enabled: 4,
			disabled: 1,
			failed: 2,
			missed: 1
		});
		expect(countByStatus(groups, 'b')).toEqual({
			all: 1,
			enabled: 1,
			disabled: 0,
			failed: 0,
			missed: 1
		});
	});
});
