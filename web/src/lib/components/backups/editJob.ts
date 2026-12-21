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

/** The timeout stays in seconds, as the API takes it, so a value of 90 s is not rounded. */
export type Form = {
	label: string;
	schedule: string;
	retention: Retention;
	timeoutS: number;
	shrinkAlert: boolean;
};

export const formOf = (j: Job): Form => ({
	label: j.label ?? '',
	schedule: j.schedule,
	retention: { ...(j.retention_pending ?? j.retention) },
	timeoutS: j.timeout_s,
	shrinkAlert: j.shrink_alert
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
	if (!Number.isInteger(f.timeoutS) || f.timeoutS < 60 || f.timeoutS > 21600)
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
	if (f.timeoutS !== j.timeout_s) p.timeout_s = f.timeoutS;
	if (f.shrinkAlert !== j.shrink_alert) p.shrink_alert = f.shrinkAlert;
	return p;
}
