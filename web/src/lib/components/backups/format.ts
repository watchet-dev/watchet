// Formatting and small rules shared by the backups screens.
import type { Job, JobStatus, MaintenanceWindow, Run, RunStatus } from '#lib/api/types/backups.js';
import { i18n, t, tn } from '#lib/i18n/index.svelte.js';
import type { Tone } from '#lib/components/common/styles.js';
import { userTz } from '#lib/utils/time.js';
import { describeSchedule, nextRuns } from './cron.js';

export function duration(ms: number | null | undefined): string {
	if (ms == null) return '—';
	const s = Math.round(ms / 1000);
	if (s < 60) return t('backups.dur.s', { s });
	const m = Math.floor(s / 60);
	if (m < 60) return t('backups.dur.ms', { m, s: s % 60 });
	return t('backups.dur.hm', { h: Math.floor(m / 60), m: m % 60 });
}

/** "13:00" today, "Dec 4, 13:00" otherwise, in the user's zone. */
export function when(ms: number | null | undefined, now = Date.now()): string {
	if (ms == null) return '—';
	const tz = userTz();
	const day = (x: number) => new Intl.DateTimeFormat('en-CA', { timeZone: tz }).format(x);
	const opts: Intl.DateTimeFormatOptions =
		day(ms) === day(now)
			? { timeZone: tz, hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }
			: {
					timeZone: tz,
					month: 'short',
					day: 'numeric',
					hour: '2-digit',
					minute: '2-digit',
					hourCycle: 'h23'
				};
	return new Intl.DateTimeFormat(i18n.lang, opts).format(ms);
}

/** "4 min ago", "3 h ago", "2 d ago". */
export function ago(ms: number | null | undefined, now = Date.now()): string {
	if (ms == null) return t('backups.never');
	const min = Math.max(0, Math.round((now - ms) / 60_000));
	if (min < 1) return t('backups.ago.now');
	if (min < 60) return tn('backups.ago.min', min);
	const h = Math.round(min / 60);
	if (h < 48) return tn('backups.ago.h', h);
	return tn('backups.ago.d', Math.round(h / 24));
}

/** "in 3 d 4 h" for the pending retention countdown. */
export function countdown(ms: number, now = Date.now()): string {
	const min = Math.max(0, Math.round((ms - now) / 60_000));
	const d = Math.floor(min / 1440);
	const h = Math.floor((min % 1440) / 60);
	return d > 0 ? t('backups.in_dh', { d, h }) : t('backups.in_hm', { h, m: min % 60 });
}

/** The cleanup window (S5-POL-2): open since `open_ms`, or closing at a set `close_ms` still ahead. */
export function windowPhase(
	w: MaintenanceWindow | null,
	now = Date.now()
): { phase: 'none' | 'open' | 'closing'; at: number | null } {
	if (!w) return { phase: 'none', at: null };
	if (w.close_ms != null && w.close_ms > now) return { phase: 'closing', at: w.close_ms };
	return { phase: 'open', at: w.open_ms };
}

export function scheduleText(expr: string): string {
	const s = describeSchedule(expr);
	if (s.kind === 'daily') return t('backups.sched.daily', { time: s.time });
	if (s.kind === 'weekly')
		return t('backups.sched.weekly', { time: s.time, day: t(`backups.dow.${s.day}`) });
	if (s.kind === 'hours') return tn('backups.sched.hours', s.n);
	return expr;
}

/**
 * A schedule as the hub runs it, in UTC (S5-SCH-1), with the next slot in the user's zone when
 * that zone shows another time: "Daily at 03:00 UTC (06:00 your time)". Intervals need no zone.
 */
export function scheduleLabel(expr: string, now = Date.now(), tz = userTz()): string {
	const s = describeSchedule(expr);
	if (s.kind === 'hours') return scheduleText(expr);
	const label = `${scheduleText(expr)} UTC`;
	const next = nextRuns(expr, 'UTC', now, 1)[0];
	if (s.kind === 'cron' || next == null) return label;
	const clock = (zone: string | undefined) =>
		new Intl.DateTimeFormat(i18n.lang, {
			timeZone: zone,
			weekday: s.kind === 'weekly' ? 'short' : undefined,
			hour: '2-digit',
			minute: '2-digit',
			hourCycle: 'h23'
		}).format(next);
	const local = clock(tz);
	return local === clock('UTC') ? label : `${label} ${t('backups.sched.local', { time: local })}`;
}

/** The hub's fixed maintenance slot (S5-MAI-1). */
export const MAINTENANCE_CRON = '0 4 * * 0';

/** The row's status: what a developer should look at first. */
/** The owner's label of a job, else its source name (S5-VAL-3). */
export const jobName = (j: Job): string => j.label ?? j.source.name;

export function jobTone(j: Job): Tone {
	if (j.source.error || (!j.source.present && j.enabled)) return 'danger';
	if (!j.enabled) return 'neutral';
	if (j.missed_since_ms != null) return 'danger';
	if (j.active_run_id) return 'info';
	return statusTone(j.last_status);
}

export function statusTone(s: JobStatus | RunStatus): Tone {
	if (s === 'success') return 'success';
	if (s === 'failed') return 'danger';
	if (s === 'outcome_unknown') return 'warning';
	if (s === 'queued' || s === 'running') return 'info';
	return 'neutral';
}

export const runSort = (a: Run, b: Run) => a.created_ms - b.created_ms;

/** Idempotency key for Run now and maintenance (S5-API-3/4): a retry of one click repeats it. */
// crypto.randomUUID exists only in secure contexts (HTTPS, localhost); a hub opened over plain HTTP lacks it,
// while getRandomValues works everywhere.
export const requestId = () =>
	Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
		b.toString(16).padStart(2, '0')
	).join('');
