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
