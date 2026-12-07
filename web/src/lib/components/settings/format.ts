// Formatting for the settings and admin screens (docs/design/app.md, "Formatting").
import { i18n, t } from '#lib/i18n/index.svelte.js';

const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

/** Absolute date and time in the browser's zone, for tooltips and tables. */
export function dateTime(ms: number): string {
	return new Intl.DateTimeFormat(i18n.lang, { dateStyle: 'medium', timeStyle: 'short' }).format(ms);
}

/** "3m ago" within 24 h, the date after that. */
export function relTime(ms: number, now = Date.now()): string {
	const d = now - ms;
	if (d < MIN) return t('settings.time.now');
	if (d < HOUR) return t('settings.time.min_ago', { n: Math.floor(d / MIN) });
	if (d < DAY) return t('settings.time.h_ago', { n: Math.floor(d / HOUR) });
	return new Intl.DateTimeFormat(i18n.lang, { dateStyle: 'medium' }).format(ms);
}

/** Largest two units of a duration in seconds: "2d 4h", "45s". */
export function duration(s: number): string {
	const parts: [number, string][] = [
		[Math.floor(s / 86_400), 'd'],
		[Math.floor((s % 86_400) / 3600), 'h'],
		[Math.floor((s % 3600) / 60), 'm'],
		[Math.floor(s % 60), 's']
	];
	const first = parts.findIndex(([n]) => n > 0);
	if (first < 0) return t('settings.unit.s', { n: 0 });
	return parts
		.slice(first, first + 2)
		.filter(([n]) => n > 0)
		.map(([n, u]) => t(`settings.unit.${u}`, { n }))
		.join(' ');
}

const UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];

/** Binary units with one decimal: "1.4 GiB". */
export function bytes(n: number): string {
	let v = n;
	let i = 0;
	while (v >= 1024 && i < UNITS.length - 1) {
		v /= 1024;
		i++;
	}
	const num = new Intl.NumberFormat(i18n.lang, { maximumFractionDigits: i === 0 ? 0 : 1 }).format(
		v
	);
	return `${num} ${UNITS[i]}`;
}

/** Whole days left until `ms`, never below zero. */
export function daysLeft(ms: number, now = Date.now()): number {
	return Math.max(0, Math.ceil((ms - now) / DAY));
}

/** A Go time.Time in JSON; the zero value ("0001-01-01T00:00:00Z") means "never". */
export function goTime(s: string): number | null {
	const ms = Date.parse(s);
	return Number.isNaN(ms) || ms <= 0 ? null : ms;
}
