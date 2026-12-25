// How the public page reads what the hub gives it. Texts are in the page's own language, times in its zone.
import type { Lang } from '#lib/api/types/core.js';
import type { PageLang, PublicBlock, PublicDay, PublicState } from '#lib/api/types/status.js';
import type { Tone } from '#lib/components/common/styles.js';
import { downtimeTone, type DayTone } from '#lib/components/sites/chart.js';
import { i18n, t, tn } from '#lib/i18n/index.svelte.js';
import { formatDurationShort, formatUptime } from '#lib/utils/format.js';

/** The language a page speaks: the one set, or the first of the visitor's languages Watchet has (S21-UI-2). */
export function pageLang(set: PageLang, visitor: readonly string[]): Lang {
	if (set !== 'auto') return set;
	const known = visitor.map((tag) => tag.toLowerCase().split('-')[0]);
	return known.find((lang) => lang === 'en' || lang === 'ru') ?? 'en';
}

export const stateTone: Record<PublicState, Tone> = {
	up: 'success',
	degraded: 'warning',
	down: 'danger',
	maintenance: 'info',
	paused: 'neutral',
	unknown: 'neutral'
};

/** The state a block shows: trouble under maintenance reads as maintenance. */
export const blockState = (b: Pick<PublicBlock, 'state' | 'maintenance'>): PublicState | null =>
	b.maintenance ? 'maintenance' : (b.state ?? null);

/** Whether incidents of a kind show on status pages: only those that take an object down (S21-INC-1). */
export const onStatusPages = (kind: string) =>
	['site_down', 'site_degraded', 'heartbeat_down', 'server_offline'].includes(kind);

export type Bar = { key: string; tone: DayTone | null; height: number; day: string; text: string };

/** "Dec 6" of a day that already is in the page's zone. */
export function dayLabel(day: string): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		day: 'numeric',
		month: 'short',
		timeZone: 'UTC'
	}).format(Date.parse(`${day}T00:00:00Z`));
}

/** Percent, never rounded up: 99.996 → "99.99%". */
export const uptimeText = (percent: number) => formatUptime(percent / 100);

function uptimeBar(d: PublicDay): Omit<Bar, 'key' | 'day'> {
	const maintenance = d.maintenance_s
		? t('status.day.maintenance', { d: formatDurationShort(d.maintenance_s * 1000) })
		: '';
	if (d.uptime == null)
		return {
			tone: maintenance ? 'info' : null,
			height: 1,
			text: maintenance || t('status.day.no_data')
		};
	const text = t('status.day.uptime', { p: uptimeText(d.uptime) });
	const tone = d.uptime < 100 ? downtimeTone(d.uptime / 100) : maintenance ? 'info' : 'success';
	return { tone, height: 1, text: maintenance ? `${text}, ${maintenance}` : text };
}

function backupBar(d: PublicDay): Omit<Bar, 'key' | 'day'> {
	if (!d.backup) return { tone: null, height: 1, text: t('status.day.no_backup') };
	const ok = d.backup === 'ok';
	return {
		tone: ok ? 'success' : 'danger',
		height: 1,
		text: t(ok ? 'status.day.backup_ok' : 'status.day.backup_failed')
	};
}

/** The bars of a block's days, one per day, today last. */
export function barsOf(b: Pick<PublicBlock, 'kind' | 'days'>): Bar[] {
	const days = b.days ?? [];
	const most = Math.max(1, ...days.map((d) => d.events ?? 0));
	return days.map((d) => {
		const bar =
			b.kind === 'error_project'
				? {
						tone: d.events ? ('info' as const) : null,
						// A day with one event stays visible next to a day with thousands.
						height: d.events ? Math.max(0.12, d.events / most) : 0.04,
						text: tn('status.day.events', d.events ?? 0)
					}
				: b.kind === 'backup_job'
					? backupBar(d)
					: uptimeBar(d);
		return { ...bar, key: d.day, day: dayLabel(d.day) };
	});
}

const STEP = 15 * 60_000;
const SLOTS = 96;

/** A day of load in 15-minute places, today's end last; a place without a value is a gap in the line. */
export function loadSlots(points: { ts_ms: number; value: number }[], now: number) {
	const last = Math.floor(now / STEP) * STEP;
	const out = Array.from({ length: SLOTS }, (_, i) => ({
		ts_ms: last - (SLOTS - 1 - i) * STEP,
		value: null as number | null
	}));
	for (const p of points) {
		const i = SLOTS - 1 - Math.round((last - Math.floor(p.ts_ms / STEP) * STEP) / STEP);
		if (i >= 0 && i < SLOTS) out[i].value = p.value;
	}
	return out;
}

/** The newest value and whether it is of now: a server that fell silent shows when its value was taken. */
export function newest(slots: ReturnType<typeof loadSlots>) {
	const i = slots.findLastIndex((s) => s.value != null);
	return i < 0 ? null : { ...slots[i], current: i >= slots.length - 2 };
}

/** "Dec 6, 14:08" in the page's zone. */
export function pageTime(ms: number, zone: string): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		day: 'numeric',
		month: 'short',
		hour: '2-digit',
		minute: '2-digit',
		timeZone: zone
	}).format(ms);
}

/** Start and end of a time: the day of the end only when it is another day. */
export function pageSpan(start: number, end: number, zone: string): string {
	return new Intl.DateTimeFormat(i18n.lang, {
		day: 'numeric',
		month: 'short',
		hour: '2-digit',
		minute: '2-digit',
		timeZone: zone
	}).formatRange(start, end);
}
