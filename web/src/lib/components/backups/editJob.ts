// The edit sheet's form rules (S5-VAL-1, S5-VAL-3) and the PATCH body with only the changed fields.
import type { Job, JobPatch, Retention } from '#lib/api/types/backups.js';
import { parseCron } from './cron.js';

export const PRESETS = [
	{ id: 'daily3', cron: '0 3 * * *' },
	{ id: 'every12', cron: '0 */12 * * *' },
	{ id: 'every6', cron: '0 */6 * * *' },
	{ id: 'weekly', cron: '0 3 * * 0' }
] as const;

export const RETENTION_KEYS = ['last', 'daily', 'weekly', 'monthly'] as const;

export type Form = { label: string; schedule: string; retention: Retention; timeoutMin: number };

export const formOf = (j: Job): Form => ({
	label: j.label ?? '',
	schedule: j.schedule,
	retention: { ...(j.retention_pending ?? j.retention) },
	timeoutMin: Math.round(j.timeout_s / 60)
});

export type FormErrors = Partial<Record<'label' | 'schedule' | 'retention' | 'timeout_s', string>>;

/** Error keys (backups.edit.err.*) for what the hub would refuse; the hub stays the judge. */
export function validate(f: Form): FormErrors {
	const e: FormErrors = {};
	if ([...f.label.trim()].length > 80) e.label = 'label';
	const s = f.schedule.trim();
	if (s.length < 9 || s.length > 100 || !parseCron(s)) e.schedule = 'schedule';
	const vals = RETENTION_KEYS.map((k) => f.retention[k]);
	if (vals.some((v) => !Number.isInteger(v) || v < 0 || v > 1000) || vals.every((v) => v === 0))
		e.retention = 'retention';
	if (!Number.isInteger(f.timeoutMin) || f.timeoutMin < 1 || f.timeoutMin > 360)
		e.timeout_s = 'timeout';
	return e;
}

const sameRetention = (a: Retention, b: Retention) => RETENTION_KEYS.every((k) => a[k] === b[k]);

/** A retention lower in any field waits 7 days (§3a); the hub decides, this only warns. */
export const lowers = (from: Retention, to: Retention) =>
	RETENTION_KEYS.some((k) => to[k] < from[k]);

export function patchOf(j: Job, f: Form): JobPatch {
	const p: JobPatch = {};
	const label = f.label.trim();
	if (label !== (j.label ?? '')) p.label = label;
	const schedule = f.schedule.trim();
	if (schedule !== j.schedule) p.schedule = schedule;
	if (!sameRetention(f.retention, j.retention_pending ?? j.retention))
		p.retention = { ...f.retention };
	if (f.timeoutMin * 60 !== j.timeout_s) p.timeout_s = f.timeoutMin * 60;
	return p;
}
