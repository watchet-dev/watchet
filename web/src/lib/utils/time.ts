// Dates and relative times through Intl in the current UI language. All API times are unix ms;
// absolute times show in the user's time zone (`tz` of /me), else the browser's.
import { i18n } from '#lib/i18n/index.svelte.js';
import { auth } from '#lib/stores/auth.svelte.js';

/** The signed-in user's IANA zone, or undefined for the browser's zone. */
export const userTz = (): string | undefined => auth.me?.user.tz || undefined;

const steps: [Intl.RelativeTimeFormatUnit, number][] = [
	['second', 60],
	['minute', 60],
	['hour', 24],
	['day', 30],
	['month', 12],
	['year', Infinity]
];

/**
 * "4 seconds ago", "in 3 days"; under 5 s → "now". `style` 'short' gives the table form
 * ("3 min. ago", "3 мин. назад").
 */
export function timeAgo(
	ms: number,
	now = Date.now(),
	style: Intl.RelativeTimeFormatStyle = 'long'
): string {
	const rtf = new Intl.RelativeTimeFormat(i18n.lang, { numeric: 'auto', style });
	let v = (ms - now) / 1000;
	if (Math.abs(v) < 5) return rtf.format(0, 'second');
	for (const [unit, size] of steps) {
		if (Math.abs(v) < size) return rtf.format(Math.round(v), unit);
		v /= size;
	}
	return rtf.format(Math.round(v), 'year');
}

/** "Dec 6, 2026, 14:08" in the given IANA zone, by default the user's. */
export function formatDateTime(ms: number, tz = userTz()): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		dateStyle: 'medium',
		timeStyle: 'short',
		timeZone: tz || undefined
	}).format(ms);
}

/** "Dec 6, 2026". */
export function formatDate(ms: number, tz = userTz()): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		dateStyle: 'medium',
		timeZone: tz || undefined
	}).format(ms);
}

/** "14:08". */
export function formatTime(ms: number, tz = userTz()): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		timeStyle: 'short',
		timeZone: tz || undefined
	}).format(ms);
}

/** "Dec 6, 2026, 14:08:31 CET": the full stamp for tooltips. */
export function formatStamp(ms: number | null | undefined, tz = userTz()): string {
	if (ms == null) return '';
	return new Intl.DateTimeFormat(i18n.lang, {
		dateStyle: 'medium',
		timeStyle: 'long',
		timeZone: tz || undefined
	}).format(ms);
}

/** "Dec 6" (no year). */
export function formatDay(ms: number, tz = userTz()): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		day: 'numeric',
		month: 'short',
		timeZone: tz || undefined
	}).format(ms);
}

/** "Sunday, December 6". */
export function formatLongDay(ms: number, tz = userTz()): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		weekday: 'long',
		day: 'numeric',
		month: 'long',
		timeZone: tz || undefined
	}).format(ms);
}

/** A Go time.Time in JSON as unix ms; the zero value ("0001-01-01T00:00:00Z") means never. */
export function goTime(s: string): number | null {
	const ms = Date.parse(s);
	return Number.isNaN(ms) || ms <= 0 ? null : ms;
}

/** Whole days left until `ms`, never below zero. */
export function daysLeft(ms: number, now = Date.now()): number {
	return Math.max(0, Math.ceil((ms - now) / 86_400_000));
}

/** Relative within the last day ("3 min. ago"), then the day ("Dec 6"): activity lists. */
export function recentTime(ms: number, now = Date.now()): string {
	return now - ms < 86_400_000 ? timeAgo(ms, now, 'short') : formatDay(ms);
}
