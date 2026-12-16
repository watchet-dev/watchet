// Formatting of the Heartbeats screens: status tones, spans of time in whole units, the schedule
// line and uptime percents.
import type { Heartbeat, HeartbeatStatus } from '#lib/api/types/heartbeats.js';
import type { Tone } from '#lib/components/common/styles.js';
import { t } from '#lib/i18n/index.svelte.js';

export const heartbeatTone: Record<HeartbeatStatus, Tone> = {
	new: 'neutral',
	up: 'ok',
	down: 'danger',
	paused: 'neutral'
};

export type Unit = 'm' | 'h' | 'd';
export const UNITS: Unit[] = ['m', 'h', 'd'];
export const UNIT_S: Record<Unit, number> = { m: 60, h: 3600, d: 86_400 };

/**
 * Seconds in the largest unit that holds them whole: 86400 → 1 d, 5400 → 90 m. A span that is not
 * whole minutes (set through the API) comes out in minutes with a fraction.
 */
export function splitSpan(s: number): { value: number; unit: Unit } {
	for (const unit of ['d', 'h'] as const)
		if (s >= UNIT_S[unit] && s % UNIT_S[unit] === 0) return { value: s / UNIT_S[unit], unit };
	return { value: Math.round((s / 60) * 100) / 100, unit: 'm' };
}

/** A span as "1 d", "12 h", "30 min". */
export function span(s: number): string {
	const { value, unit } = splitSpan(s);
	return t(`heartbeats.unit.${unit}`, { n: value });
}

/** The schedule line: "every 1 d" or the cron expression with its zone. */
export function scheduleText(
	h: Pick<Heartbeat, 'schedule_kind' | 'period_s' | 'cron' | 'time_zone'>
) {
	return h.schedule_kind === 'period'
		? t('heartbeats.schedule.every', { span: span(h.period_s) })
		: `${h.cron} · ${h.time_zone}`;
}

/** Uptime percent truncated to two decimals (never rounded up): 99.996 → "99.99". */
export function uptimePct(v: number | null | undefined): string {
	if (v == null) return '—';
	return (Math.floor(v * 100) / 100).toFixed(2);
}

/** The crontab form of a ping: quiet, with a timeout and retries, failing on an HTTP error. */
export const curlCommand = (url: string) => `curl -fsS -m 10 --retry 5 -o /dev/null ${url}`;
