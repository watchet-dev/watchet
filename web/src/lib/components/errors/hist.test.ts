import { describe, expect, it } from 'vitest';
import { HIST_PERIODS, bucketHist } from './hist.js';

const H = 3_600_000;

describe('bucketHist', () => {
	it('sums runs of hourly counts into one bar each, oldest first', () => {
		const h = { step_s: 3600, ts_ms: [0, H, 2 * H, 3 * H, 4 * H, 5 * H], n: [1, 2, 0, 4, 5, 6] };
		expect(bucketHist(h, 3)).toEqual({ step_s: 3 * 3600, ts_ms: [0, 3 * H], n: [3, 15] });
	});

	it('leaves an hourly chart as it is', () => {
		const h = { step_s: 3600, ts_ms: [0, H], n: [7, 8] };
		expect(bucketHist(h, 1)).toEqual(h);
	});
});

describe('HIST_PERIODS', () => {
	it('asks the hub only for hours it serves and splits them into whole bars', () => {
		for (const p of HIST_PERIODS) {
			expect(p.hours).toBeGreaterThanOrEqual(1);
			expect(p.hours).toBeLessThanOrEqual(720);
			expect(p.hours % p.perBar).toBe(0);
		}
	});
});
