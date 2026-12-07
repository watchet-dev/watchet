// Dates and relative times through Intl in the current UI language. All API times are unix ms.
import { i18n } from '#lib/i18n/index.svelte.js';

const steps: [Intl.RelativeTimeFormatUnit, number][] = [
	['second', 60],
	['minute', 60],
	['hour', 24],
	['day', 30],
	['month', 12],
	['year', Infinity]
];

/** "4 seconds ago", "in 3 days"; under 5 s → "now". */
export function timeAgo(ms: number, now = Date.now()): string {
	const rtf = new Intl.RelativeTimeFormat(i18n.lang, { numeric: 'auto' });
	let v = (ms - now) / 1000;
	if (Math.abs(v) < 5) return rtf.format(0, 'second');
	for (const [unit, size] of steps) {
		if (Math.abs(v) < size) return rtf.format(Math.round(v), unit);
		v /= size;
	}
	return rtf.format(Math.round(v), 'year');
}

/** "Dec 6, 2026, 14:08" in the given IANA zone (the user's `tz`), or the browser's zone. */
export function formatDateTime(ms: number, tz?: string): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		dateStyle: 'medium',
		timeStyle: 'short',
		timeZone: tz || undefined
	}).format(ms);
}

/** "Dec 6, 2026". */
export function formatDate(ms: number, tz?: string): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		dateStyle: 'medium',
		timeZone: tz || undefined
	}).format(ms);
}

/** "14:08". */
export function formatTime(ms: number, tz?: string): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		timeStyle: 'short',
		timeZone: tz || undefined
	}).format(ms);
}
