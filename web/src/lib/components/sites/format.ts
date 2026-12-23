// Formatting and small pure helpers of the Sites and SSL screens (docs/design/app.md, "Formatting").
import { i18n, t } from '#lib/i18n/index.svelte.js';
import type { SiteItem, SiteStatus } from '#lib/api/types/sites.js';
import type { Tone } from '#lib/components/common/styles.js';
import { formatDate, userTz } from '#lib/utils/time.js';

const MIN = 60_000;
const HOUR = 60 * MIN;
const DAY = 24 * HOUR;

/** "12s ago", "5m ago", "3h ago", then the date. */
export function ago(ms: number | null | undefined, now = Date.now()): string {
	if (ms == null) return '—';
	const d = Math.max(0, now - ms);
	if (d < MIN) return t('sites.ago.s', { n: Math.floor(d / 1000) });
	if (d < HOUR) return t('sites.ago.m', { n: Math.floor(d / MIN) });
	if (d < DAY) return t('sites.ago.h', { n: Math.floor(d / HOUR) });
	return formatDate(ms);
}

/** Short date and time without seconds in the user's zone, like the tooltips: "Dec 7, 14:05". */
export function shortTime(ms: number, tz = userTz()): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		day: 'numeric',
		month: 'short',
		hour: '2-digit',
		minute: '2-digit',
		timeZone: tz || undefined
	}).format(ms);
}

/** A UTC day "YYYY-MM-DD" formatted without going through local midnight. */
export function utcDay(day: string): string {
	const [y, m, d] = day.split('-').map(Number);
	return new Intl.DateTimeFormat(i18n.lang, {
		day: 'numeric',
		month: 'short',
		year: 'numeric',
		timeZone: 'UTC'
	}).format(Date.UTC(y, m - 1, d));
}

/** "182 ms"; seconds above 10 000 ms ("12.4 s"). */
export function latency(ms: number | null | undefined): string {
	if (ms == null) return '—';
	if (ms > 10_000) return `${(ms / 1000).toFixed(1)} s`;
	return `${Math.round(ms).toLocaleString('en')} ms`;
}

/** Uptime fraction as a percent, truncated (never rounded up): 0.99996 → "99.99". */
export function pct(f: number | null | undefined): string {
	if (f == null) return '—';
	return (Math.floor(f * 10_000) / 100).toFixed(2);
}

/** Largest two units: "2h 14m", "45s", "3d 4h". */
export function duration(ms: number): string {
	const s = Math.max(0, Math.round(ms / 1000));
	const units: [number, string][] = [
		[86_400, 'd'],
		[3600, 'h'],
		[60, 'm'],
		[1, 's']
	];
	const parts: string[] = [];
	let rest = s;
	for (const [size, u] of units) {
		const n = Math.floor(rest / size);
		if (n > 0 || (u === 's' && parts.length === 0)) parts.push(`${n}${u}`);
		rest -= n * size;
		if (parts.length === 2) break;
	}
	return parts.join(' ');
}

/** Interval label: "30 s", "1 min", "1 h". */
export function interval(s: number): string {
	if (s % 3600 === 0) return t('sites.unit.h', { n: s / 3600 });
	if (s % 60 === 0) return t('sites.unit.m', { n: s / 60 });
	return t('sites.unit.s', { n: s });
}

/** Status → color group shared by dots and badges. */
export const siteTone: Record<SiteStatus, Tone> = {
	up: 'ok',
	down: 'danger',
	degraded: 'warning',
	paused: 'neutral',
	unknown: 'neutral'
};

/** The URL without the scheme, for the mono line under a name. */
export function bareUrl(url: string): string {
	return url.replace(HTTP_URL, '');
}

/** What a check is about, for the mono line under a name: the bare URL, `host:port`, the host or `MX host`. */
export function siteTarget(
	s: Pick<SiteItem, 'type' | 'url' | 'host' | 'port' | 'dns_type'>
): string {
	if (s.type === 'http') return bareUrl(s.url);
	if (s.type === 'dns') return `${s.dns_type} ${s.host}`;
	if (s.type === 'ping' || s.port == null) return s.host;
	return s.host.includes(':') ? `[${s.host}]:${s.port}` : `${s.host}:${s.port}`;
}

/** The error of a ping check on a hub without unprivileged ping sockets (S11-PNG-3). */
export const PING_UNAVAILABLE = 'ping: not available on this hub';

/** Only http(s) URLs go into an href. */
export function safeHref(url: string): string | undefined {
	return HTTP_URL.test(url) ? url : undefined;
}

/** `http://` or `https://` at the start of a URL: stripped for display, required for an href. */
const HTTP_URL = /^https?:\/\//i;
