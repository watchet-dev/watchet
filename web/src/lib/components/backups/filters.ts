// Job filters of /backups (S5-VAL-2). The overview loads every job anyway for the stat cards, so the
// filters apply here with the jobs route's own `status` rules; `server` is a server id.
import type { Job, JobFilter } from '#lib/api/types/backups.js';
import type { Group } from './data.js';

export const JOB_FILTERS: JobFilter[] = ['all', 'enabled', 'disabled', 'failed', 'missed'];

export const isJobFilter = (v: string | null): v is JobFilter =>
	v != null && (JOB_FILTERS as string[]).includes(v);

/** The jobs route's `status` rule: failed counts an unknown outcome too, missed a database the agent no longer lists. */
function matches(j: Job, f: JobFilter): boolean {
	if (f === 'enabled') return j.enabled;
	if (f === 'disabled') return !j.enabled;
	if (f === 'failed') return j.last_status === 'failed' || j.last_status === 'outcome_unknown';
	if (f === 'missed') return j.missed_since_ms != null || (j.enabled && !j.source.present);
	return true;
}

const inServer = (g: Group, server: string) => !server || g.serverId === server;

/** With a status other than all, servers without a matching job drop out. */
export function filterGroups(groups: Group[], status: JobFilter, server: string): Group[] {
	const out: Group[] = [];
	for (const g of groups) {
		if (!inServer(g, server)) continue;
		if (status === 'all') {
			out.push(g);
			continue;
		}
		const jobs = g.jobs.filter((j) => matches(j, status));
		if (jobs.length) out.push({ ...g, jobs });
	}
	return out;
}

export function countByStatus(groups: Group[], server: string): Record<JobFilter, number> {
	const c: Record<JobFilter, number> = { all: 0, enabled: 0, disabled: 0, failed: 0, missed: 0 };
	for (const g of groups)
		if (inServer(g, server))
			for (const j of g.jobs) for (const f of JOB_FILTERS) if (matches(j, f)) c[f]++;
	return c;
}
