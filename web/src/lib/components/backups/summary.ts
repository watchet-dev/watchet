// The four stat cards of /backups, computed from the loaded jobs and run strips.
import type { Job, Run } from '#lib/api/types/backups.js';

export type Summary = {
	enabled: number;
	onSchedule: number;
	/** Enabled jobs whose last run failed or whose slot was missed, by name. */
	problems: Job[];
	recentGood: number;
	recentTotal: number;
	lastRun: Job | null;
	nextRun: Job | null;
};

const isProblem = (j: Job) =>
	j.enabled &&
	(j.last_status === 'failed' ||
		j.last_status === 'outcome_unknown' ||
		j.missed_since_ms != null ||
		!j.source.present ||
		j.source.error !== '');

/** Share of the workspace limit in use; the quota counts the trash too (S5-BUD-1), capped at 100. */
export const budgetPct = (used: number, trash: number, limit: number): number =>
	limit > 0 ? Math.min(100, ((used + trash) / limit) * 100) : 0;

export function summarize(jobs: Job[], runs: Record<string, Run[]>): Summary {
	const enabled = jobs.filter((j) => j.enabled);
	const problems = enabled.filter(isProblem);
	let recentGood = 0;
	let recentTotal = 0;
	for (const j of jobs)
		for (const r of runs[j.id] ?? []) {
			if (r.status === 'queued' || r.status === 'running') continue;
			recentTotal++;
			if (r.status === 'success') recentGood++;
		}
	let lastRun: Job | null = null;
	let nextRun: Job | null = null;
	for (const j of jobs) {
		if (j.last_run_ms != null && (lastRun?.last_run_ms ?? -1) < j.last_run_ms) lastRun = j;
		if (j.next_run_ms != null && (nextRun?.next_run_ms ?? Infinity) > j.next_run_ms) nextRun = j;
	}
	return {
		enabled: enabled.length,
		onSchedule: enabled.length - problems.length,
		problems,
		recentGood,
		recentTotal,
		lastRun,
		nextRun
	};
}
