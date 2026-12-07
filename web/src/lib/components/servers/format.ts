// Formatting for the servers screens (docs/design/app.md, "Formatting"): IEC sizes with one decimal,
// durations in the largest two units, relative times for the last 24 h, local time zone.
import { i18n, t } from '#lib/i18n/index.svelte.js';

const IEC = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];

/** 1536 → "1.5 KiB"; null → "—". */
export function bytes(n: number | null | undefined): string {
	if (n == null || !Number.isFinite(n)) return '—';
	let v = Math.abs(n);
	let i = 0;
	while (v >= 1024 && i < IEC.length - 1) {
		v /= 1024;
		i++;
	}
	const s = i === 0 ? String(Math.round(v)) : v.toFixed(1);
	return `${n < 0 ? '-' : ''}${s} ${IEC[i]}`;
}

export const rate = (n: number | null | undefined) => (n == null ? '—' : `${bytes(n)}/s`);

/** Number with a fixed count of decimals in the UI language; null → "—". */
export function num(n: number | null | undefined, digits = 0): string {
	if (n == null || !Number.isFinite(n)) return '—';
	return n.toLocaleString(i18n.lang, {
		minimumFractionDigits: digits,
		maximumFractionDigits: digits
	});
}

export const pct = (n: number | null | undefined) => (n == null ? '—' : `${num(n)}%`);

const UNITS: [string, number][] = [
	['d', 86400],
	['h', 3600],
	['m', 60],
	['s', 1]
];

/** Seconds → the largest two units: "2h 14m", "45s"; `parts` 1 gives "41d". */
export function duration(s: number | null | undefined, parts = 2): string {
	if (s == null || !Number.isFinite(s)) return '—';
	let rest = Math.max(0, Math.floor(s));
	const out: string[] = [];
	for (const [u, size] of UNITS) {
		const v = Math.floor(rest / size);
		if (v > 0 || (u === 's' && out.length === 0)) {
			out.push(t(`servers.unit.${u}`, { n: v }));
			rest -= v * size;
		}
		if (out.length === parts) break;
	}
	return out.join(' ');
}

/** "HH:MM" in the browser's time zone. */
export const clock = (ms: number) =>
	new Date(ms).toLocaleTimeString(i18n.lang, { hour: '2-digit', minute: '2-digit' });

/** Full timestamp with the time zone, for the hover title. */
export const stamp = (ms: number) =>
	new Intl.DateTimeFormat(i18n.lang, {
		dateStyle: 'medium',
		timeStyle: 'medium',
		timeZoneName: 'short'
	}).format(ms);

/** Relative for the last 24 h ("3m ago"), then the date and time. */
export function ago(ms: number | null | undefined, now = Date.now()): string {
	if (ms == null) return '—';
	const s = Math.max(0, (now - ms) / 1000);
	if (s < 10) return t('servers.just_now');
	if (s < 86400) return t('servers.ago', { d: duration(s, 1) });
	return new Intl.DateTimeFormat(i18n.lang, { dateStyle: 'medium', timeStyle: 'short' }).format(ms);
}
