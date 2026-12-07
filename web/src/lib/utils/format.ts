// Number formatting through Intl in the current UI language; no formatting libraries (stage-0 spec,
// "Bundle").
import { i18n } from '#lib/i18n/index.svelte.js';

/** 12345.6 → "12,346" (en) / "12 346" (ru). */
export function formatNumber(n: number, digits = 0): string {
	return new Intl.NumberFormat(i18n.lang, {
		maximumFractionDigits: digits,
		minimumFractionDigits: digits
	}).format(n);
}

/** Share of 1 as a percentage: 0.9998 → "99.98%". */
export function formatPercent(ratio: number, digits = 0): string {
	return new Intl.NumberFormat(i18n.lang, {
		style: 'percent',
		maximumFractionDigits: digits,
		minimumFractionDigits: digits
	}).format(ratio);
}

/** Milliseconds as a short duration: 950 → "950 ms", 4200 → "4.2 s", 130000 → "2 min 10 s". */
export function formatDuration(ms: number): string {
	const unit = (
		value: number,
		u: 'millisecond' | 'second' | 'minute' | 'hour' | 'day',
		digits = 0
	) =>
		new Intl.NumberFormat(i18n.lang, {
			style: 'unit',
			unit: u,
			unitDisplay: 'short',
			maximumFractionDigits: digits
		}).format(value);
	if (ms < 1000) return unit(Math.round(ms), 'millisecond');
	if (ms < 60_000) return unit(ms / 1000, 'second', ms < 10_000 ? 1 : 0);
	const s = Math.round(ms / 1000);
	const parts: [number, 'day' | 'hour' | 'minute' | 'second'][] = [
		[Math.floor(s / 86400), 'day'],
		[Math.floor((s % 86400) / 3600), 'hour'],
		[Math.floor((s % 3600) / 60), 'minute'],
		[s % 60, 'second']
	];
	const first = parts.findIndex(([v]) => v > 0);
	return parts
		.slice(first, first + 2)
		.filter(([v]) => v > 0)
		.map(([v, u]) => unit(v, u))
		.join(' ');
}

/**
 * Milliseconds in the largest `parts` units, localized: "2h 14m", "45s", "3d 2h" (en);
 * "2 ч 14 мин" (ru). Zero reads "0s".
 */
export function formatDurationShort(ms: number, parts = 2): string {
	const s = Math.max(0, Math.floor(ms / 1000));
	const all: [number, 'day' | 'hour' | 'minute' | 'second'][] = [
		[Math.floor(s / 86400), 'day'],
		[Math.floor((s % 86400) / 3600), 'hour'],
		[Math.floor((s % 3600) / 60), 'minute'],
		[s % 60, 'second']
	];
	const unit = (v: number, u: (typeof all)[number][1]) =>
		new Intl.NumberFormat(i18n.lang, { style: 'unit', unit: u, unitDisplay: 'narrow' }).format(v);
	const first = all.findIndex(([v]) => v > 0);
	if (first < 0) return unit(0, 'second');
	return all
		.slice(first, first + parts)
		.filter(([v]) => v > 0)
		.map(([v, u]) => unit(v, u))
		.join(' ');
}

/** Uptime ratio as a percentage, truncated, never rounded up: 0.99996 → "99.99%". */
export function formatUptime(ratio: number, digits = 2): string {
	const f = 10 ** digits;
	// The epsilon keeps float noise (0.29 * 10000 = 2899.999…) from dropping a digit.
	return formatPercent(Math.floor(ratio * 100 * f + 1e-9) / f / 100, digits);
}
