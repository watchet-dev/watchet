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

/** Uptime bar color of a day: no data → none (track), 100 % → ok, ≥ 99 % → warning, else danger. */
export function dayTone(d: UptimeDay): Tone | null {
	if (d.pct == null) return null;
	if (d.pct >= 1) return 'ok';
	if (d.pct >= 0.99) return 'warning';
	return 'danger';
}

/** SVG path of a series scaled into w×h (y grows down); null values break the line. */
export function sparkPaths(ms: (number | null)[], max: number, w: number, h: number) {
	const n = ms.length;
	let d = '';
	let last: [number, number] | null = null;
	let pen = false;
	const top = max > 0 ? max : 1;
	for (let i = 0; i < n; i++) {
		const v = ms[i];
		if (v == null) {
			pen = false;
			continue;
		}
		const x = n > 1 ? (i / (n - 1)) * w : w;
		const y = h - 1 - (Math.min(v, top) / top) * (h - 2);
		d += `${pen ? 'L' : 'M'}${x.toFixed(1)},${y.toFixed(1)}`;
		pen = true;
		last = [x, y];
	}
	return { d, last };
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
	/** Mean of every hourly sparkline value of the last 24 h. */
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
