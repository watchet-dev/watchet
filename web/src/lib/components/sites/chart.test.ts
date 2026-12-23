import { describe, expect, it } from 'vitest';
import type { UptimeDay } from '#lib/api/types/sites.js';
import { dayTone } from './chart.js';

const day = (pct: number | null, maintenance_s = 0): UptimeDay => ({
	day: '2026-12-01',
	pct,
	avg_ms: null,
	partial: false,
	maintenance_s
});

describe('dayTone', () => {
	it('colors a day by its uptime', () => {
		expect([null, 1, 0.9999, 0.995, 0.9949, 0.99, 0.9899].map((p) => dayTone(day(p)))).toEqual([
			null,
			'ok',
			'caution',
			'caution',
			'warning',
			'warning',
			'danger'
		]);
	});

	it('S20-UI-2 gives a day down only inside maintenance a color of its own', () => {
		expect(dayTone(day(1, 600))).toBe('info');
		expect(dayTone(day(null, 86_400))).toBe('info');
		// Downtime outside the window still decides the color.
		expect(dayTone(day(0.992, 600))).toBe('warning');
	});
});
