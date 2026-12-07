// Formatting per docs/design/app.md "Formatting". Shared by the overview and notifications areas until the
// primitives are deduplicated.
import { ApiError } from '#lib/api/http.js';
import { i18n, t } from '#lib/i18n/index.svelte.js';

const MIN = 60_000;
const DAY = 24 * 60 * MIN;

/** Largest two units: "2h 14m", "45s", "3d 2h". */
export function duration(ms: number, units = 2): string {
	const s = Math.max(0, Math.floor(ms / 1000));
	const vals = [
		Math.floor(s / 86_400),
		Math.floor(s / 3_600) % 24,
		Math.floor(s / 60) % 60,
		s % 60
	];
	const labels = [
		t('overview.fmt.d'),
		t('overview.fmt.h'),
		t('overview.fmt.m'),
		t('overview.fmt.s')
	];
	const i = vals.findIndex((v) => v > 0);
	if (i < 0) return `0${labels[3]}`;
	const out = `${vals[i]}${labels[i]}`;
	return units > 1 && i < 3 && vals[i + 1] > 0 ? `${out} ${vals[i + 1]}${labels[i + 1]}` : out;
}

/** Relative for the last 24 h ("3m ago"), then the date. */
export function ago(ms: number, now = Date.now()): string {
	const d = now - ms;
	if (d < MIN) return t('overview.fmt.just_now');
	if (d < DAY) return t('overview.fmt.ago', { d: duration(d, 1) });
	return date(ms);
}

export const date = (ms: number) =>
	new Intl.DateTimeFormat(i18n.lang, { day: 'numeric', month: 'short' }).format(ms);

export const clock = (ms: number) =>
	new Intl.DateTimeFormat(i18n.lang, { hour: '2-digit', minute: '2-digit' }).format(ms);

/** Absolute timestamp with time zone, for tooltips. */
export const stamp = (ms: number) =>
	new Intl.DateTimeFormat(i18n.lang, { dateStyle: 'medium', timeStyle: 'medium' }).format(ms);

export const long = (ms: number) =>
	new Intl.DateTimeFormat(i18n.lang, { weekday: 'long', day: 'numeric', month: 'long' }).format(ms);

export const num = (n: number) => new Intl.NumberFormat(i18n.lang).format(n);

/** Uptime is truncated, never rounded up: 99.996 → "99.99". */
export const pct = (n: number) => (Math.floor(n * 100) / 100).toFixed(2);

/** The user-facing text of a failed request, in the UI language where the code is a common one. */
export function errorText(e: unknown): string {
	if (!(e instanceof ApiError)) return t('common.error.internal');
	if (e.isNetwork) return t('common.error.network');
	if (e.status === 429) return t('common.error.rate_limited', { s: e.retryAfter || 60 });
	if (e.status >= 500) return t('common.error.internal');
	if (e.status === 403) return t('common.error.forbidden');
	if (e.status === 404) return t('common.error.not_found');
	return e.message;
}
