// Formatting helpers of the Errors area: times in the user's time zone, sizes, numbers, error texts.
import { ApiError } from '#lib/api/http.js';
import { i18n, t } from '#lib/i18n/index.svelte.js';
import { auth } from '#lib/stores/auth.svelte.js';

const tz = () => auth.me?.user.tz || undefined;

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
	['year', 365 * 86400_000],
	['month', 30 * 86400_000],
	['day', 86400_000],
	['hour', 3600_000],
	['minute', 60_000]
];

/** "41 min ago", "3 days ago"; under a minute: "now". */
export function ago(ms: number, now = Date.now()): string {
	const rtf = new Intl.RelativeTimeFormat(i18n.lang, { numeric: 'auto', style: 'short' });
	const d = ms - now;
	for (const [unit, size] of UNITS)
		if (Math.abs(d) >= size) return rtf.format(Math.round(d / size), unit);
	return t('errors.time.now');
}

export const dateTime = (ms: number) =>
	new Intl.DateTimeFormat(i18n.lang, {
		dateStyle: 'medium',
		timeStyle: 'short',
		timeZone: tz()
	}).format(ms);

export const shortDate = (ms: number) =>
	new Intl.DateTimeFormat(i18n.lang, { month: 'short', day: 'numeric', timeZone: tz() }).format(ms);

export const clock = (ms: number, seconds = false) =>
	new Intl.DateTimeFormat(i18n.lang, {
		hour: '2-digit',
		minute: '2-digit',
		second: seconds ? '2-digit' : undefined,
		hourCycle: 'h23',
		timeZone: tz()
	}).format(ms);

export const num = (n: number) => new Intl.NumberFormat(i18n.lang).format(n);

export function bytes(n: number): string {
	const units = ['B', 'KB', 'MB', 'GB'];
	let i = 0;
	while (n >= 1024 && i < units.length - 1) {
		n /= 1024;
		i++;
	}
	return `${new Intl.NumberFormat(i18n.lang, { maximumFractionDigits: i ? 1 : 0 }).format(n)} ${units[i]}`;
}

/** The text a user sees for a failed request, in the UI language. */
export function errText(e: unknown): string {
	if (!(e instanceof ApiError)) return t('common.error.internal');
	if (e.isNetwork) return t('common.error.network');
	if (e.code === 'rate_limited') return t('common.error.rate_limited', { s: e.retryAfter || 60 });
	if (e.status === 403) return t('common.error.forbidden');
	if (e.status === 404) return t('common.error.not_found');
	if (e.code === 'quota_exceeded') return t('errors.error.quota');
	if (e.code === 'busy') return t('errors.error.busy');
	if (e.status === 400 || e.status === 422) return t('errors.error.invalid');
	return t('common.error.internal');
}

/** First field error of a failed write, for a field-level message. */
export const fieldErr = (e: unknown, field: string) =>
	e instanceof ApiError && e.fields[field] ? t('errors.error.field_invalid') : '';

export type Tone = 'danger' | 'warning' | 'info' | 'neutral' | 'success';

export const levelTone = (l: string): Tone =>
	l === 'fatal' || l === 'error'
		? 'danger'
		: l === 'warning'
			? 'warning'
			: l === 'info'
				? 'info'
				: 'neutral';

export const TONE_BADGE: Record<Tone, string> = {
	danger: 'bg-danger-tint border-danger-edge text-danger',
	warning: 'bg-warning-tint border-warning-edge text-warning',
	info: 'bg-info-tint border-info-edge text-info',
	success: 'bg-success-tint border-success-edge text-success',
	neutral: 'bg-neutral-tint border-neutral-edge text-text-secondary'
};

export const TONE_BAR: Record<Tone, string> = {
	danger: 'bg-danger',
	warning: 'bg-warning',
	info: 'bg-info',
	success: 'bg-success',
	neutral: 'bg-neutral'
};
