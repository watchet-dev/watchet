// Formatting and small rules shared by the backups screens.
import { ApiError } from '#lib/api/http.js';
import type { Job, JobStatus, Run, RunStatus } from '#lib/api/types/backups.js';
import { i18n, t, tn } from '#lib/i18n/index.svelte.js';
import { auth } from '#lib/stores/auth.svelte.js';
import { describeSchedule } from './cron.js';

const UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];

export function bytes(n: number | null | undefined): string {
	if (n == null) return '—';
	let v = n;
	let u = 0;
	while (v >= 1024 && u < UNITS.length - 1) {
		v /= 1024;
		u++;
	}
	const digits = u === 0 || v >= 100 ? 0 : 1;
	return `${new Intl.NumberFormat(i18n.lang, { maximumFractionDigits: digits }).format(v)} ${UNITS[u]}`;
}

export function duration(ms: number | null | undefined): string {
	if (ms == null) return '—';
	const s = Math.round(ms / 1000);
	if (s < 60) return t('backups.dur.s', { s });
	const m = Math.floor(s / 60);
	if (m < 60) return t('backups.dur.ms', { m, s: s % 60 });
	return t('backups.dur.hm', { h: Math.floor(m / 60), m: m % 60 });
}

const userTz = () => auth.me?.user.tz || undefined;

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

/** Full date and time with the zone name, for tooltips and the token expiry. */
export function fullTime(ms: number, tz = userTz()): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		timeZone: tz,
		dateStyle: 'medium',
		timeStyle: 'short',
		hourCycle: 'h23'
	}).format(ms);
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

export function scheduleText(expr: string): string {
	const s = describeSchedule(expr);
	if (s.kind === 'daily') return t('backups.sched.daily', { time: s.time });
	if (s.kind === 'weekly')
		return t('backups.sched.weekly', { time: s.time, day: t(`backups.dow.${s.day}`) });
	if (s.kind === 'hours') return tn('backups.sched.hours', s.n);
	return expr;
}

export type Tone = 'success' | 'danger' | 'warning' | 'info' | 'neutral';

/** The row's status: what a developer should look at first. */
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

export const toneText: Record<Tone, string> = {
	success: 'text-success',
	danger: 'text-danger',
	warning: 'text-warning',
	info: 'text-info',
	neutral: 'text-text-tertiary'
};

export const toneBg: Record<Tone, string> = {
	success: 'bg-success',
	danger: 'bg-danger',
	warning: 'bg-warning',
	info: 'bg-info',
	neutral: 'bg-neutral'
};

export const runSort = (a: Run, b: Run) => a.created_ms - b.created_ms;

const OWN_CODES = new Set([
	'backup_running',
	'agent_offline',
	'invalid_state',
	'password_invalid',
	'confirm_invalid',
	'confirm_required'
]);
const COMMON_CODES = new Set(['forbidden', 'not_found', 'internal']);

/** The message of a failed request, in the UI language where the code is known. */
export function errorText(e: unknown): string {
	if (!(e instanceof ApiError)) return t('common.error.internal');
	if (e.isNetwork) return t('common.error.network');
	if (e.code === 'rate_limited') return t('common.error.rate_limited', { s: e.retryAfter || 60 });
	if (OWN_CODES.has(e.code)) return t(`backups.error.${e.code}`);
	if (COMMON_CODES.has(e.code)) return t(`common.error.${e.code}`);
	if (e.status >= 500) return t('common.error.internal');
	return e.message;
}

/** Idempotency key for Run now and maintenance (S5-API-3/4): a retry of one click repeats it. */
export const requestId = () => crypto.randomUUID().replaceAll('-', '');
