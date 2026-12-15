import { describe, expect, it } from 'vitest';
import { BAR_RANGES, barDays, TREND_RANGES, trendHours } from './periods.js';

// The hub answers 400 outside these bounds (S2-API-10: hours 1–168; S2-API-19 and route 99: days 1–90).
describe('periods', () => {
	it('asks for at most 90 days of uptime bars', () => {
		for (const r of BAR_RANGES) expect(barDays[r]).toBeGreaterThanOrEqual(1);
		expect(Math.max(...BAR_RANGES.map((r) => barDays[r]))).toBe(90);
	});

	it('asks for at most 168 hours of sparkline', () => {
		expect(TREND_RANGES.map((r) => trendHours[r])).toEqual([24, 168]);
	});
});
