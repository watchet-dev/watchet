// Periods of the issue histogram. The hub always answers in hourly buckets (1 to 720 hours); longer
// periods are summed into wider bars so the chart stays readable in its narrow column.
import type { Histogram } from '#lib/api/types/errors.js';

export const HIST_PERIODS = [
	{ key: '24h', hours: 24, perBar: 1 },
	{ key: '7d', hours: 168, perBar: 6 },
	{ key: '30d', hours: 720, perBar: 24 }
] as const;
export type HistPeriod = (typeof HIST_PERIODS)[number]['key'];

/** Sums each run of `per` buckets into one bar that starts at the run's first bucket. */
export function bucketHist(h: Histogram, per: number): Histogram {
	if (per <= 1) return h;
	const out: Histogram = { step_s: h.step_s * per, ts_ms: [], n: [] };
	for (let i = 0; i < h.n.length; i += per) {
		out.ts_ms.push(h.ts_ms[i]);
		out.n.push(h.n.slice(i, i + per).reduce((a, b) => a + b, 0));
	}
	return out;
}
