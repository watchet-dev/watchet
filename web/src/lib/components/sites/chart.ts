// Pure geometry for sparklines and summaries of the Sites list.
import type { SiteItem, Sparklines, UptimeDay } from '#lib/api/types/sites.js';
import type { Tone } from '#lib/components/common/styles.js';

/** CSS color per tone, for SVG strokes and uptime segments. */
export const toneColor: Record<Tone, string> = {
	success: 'var(--color-success)',
	ok: 'var(--color-success)',
	danger: 'var(--color-danger)',
	warning: 'var(--color-warning)',
	info: 'var(--color-info)',
	neutral: 'var(--color-neutral)'
};

/**
 * Uptime bar color of a day: no data → none (track), 100 % → ok, ≥ 99 % → warning, else danger; a day
 * that was down only inside maintenance windows → info (S20-UI-2).
 */
export function dayTone(d: UptimeDay): Tone | null {
	if (d.maintenance_s > 0 && (d.pct == null || d.pct >= 1)) return 'info';
	if (d.pct == null) return null;
	if (d.pct >= 1) return 'ok';
	if (d.pct >= 0.99) return 'warning';
	return 'danger';
}

/** The highest value across every sparkline: one y scale per table. */
export function sharedMax(sp: Sparklines | undefined): number {
	let m = 0;
	for (const s of Object.values(sp ?? {})) for (const v of s.ms) if (v != null && v > m) m = v;
	return m;
}

export type SitesSummary = {
	total: number;
	active: number;
	up: number;
	down: number;
	degraded: number;
	paused: number;
	/** Mean of the sites' 24 h uptime, null when none has data. */
	uptime24: number | null;
	/** Mean of every hourly sparkline value of the picked period. */
	avgMs: number | null;
};

export function summarize(items: SiteItem[], sp: Sparklines | undefined): SitesSummary {
	const by = (s: SiteItem['status']) => items.filter((x) => x.status === s).length;
	const ups = items.map((x) => x.uptime_24h).filter((v): v is number => v != null);
	const ms = Object.values(sp ?? {})
		.flatMap((s) => s.ms)
		.filter((v): v is number => v != null);
	const paused = by('paused');
	return {
		total: items.length,
		active: items.length - paused,
		up: by('up'),
		down: by('down'),
		degraded: by('degraded'),
		paused,
		uptime24: ups.length ? ups.reduce((a, b) => a + b, 0) / ups.length : null,
		avgMs: ms.length ? ms.reduce((a, b) => a + b, 0) / ms.length : null
	};
}
