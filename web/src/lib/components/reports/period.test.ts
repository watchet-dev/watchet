import { describe, expect, it } from 'vitest';
import { daysOf, presetOf, today, validDays, zoneOr } from './period.js';

describe('days of a report', () => {
	it('S21-REP-1 counts the presets from today', () => {
		expect(daysOf('last_month', '2026-01-01')).toEqual({ from: '2025-12-01', to: '2025-12-31' });
		expect(daysOf('last_month', '2028-03-31')).toEqual({ from: '2028-02-01', to: '2028-02-29' });
		expect(daysOf('this_month', '2026-03-05')).toEqual({ from: '2026-03-01', to: '2026-03-05' });
		expect(daysOf('last_30', '2026-03-05')).toEqual({ from: '2026-02-04', to: '2026-03-05' });
	});

	it('takes the last whole week from Monday to Sunday', () => {
		const week = { from: '2025-12-22', to: '2025-12-28' };
		for (const now of ['2025-12-29', '2026-01-01', '2026-01-04'])
			expect(daysOf('last_week', now)).toEqual(week);
	});

	it('names the preset of days from a link', () => {
		expect(presetOf({ from: '2025-12-01', to: '2025-12-31' }, '2026-01-10')).toBe('last_month');
		expect(presetOf({ from: '2025-12-02', to: '2025-12-31' }, '2026-01-10')).toBe('custom');
	});

	it('S21-REP-1 takes 1 to 366 days', () => {
		expect(validDays({ from: '2026-01-01', to: '2026-01-01' })).toBe(true);
		expect(validDays({ from: '2025-01-01', to: '2026-01-01' })).toBe(true);
		expect(validDays({ from: '2025-01-01', to: '2026-01-02' })).toBe(false);
		expect(validDays({ from: '2026-01-02', to: '2026-01-01' })).toBe(false);
		expect(validDays({ from: '', to: '2026-01-01' })).toBe(false);
	});

	it('takes today from the zone of the report', () => {
		const now = Date.parse('2026-01-01T22:30:00Z');
		expect(today('UTC', now)).toBe('2026-01-01');
		expect(today('Europe/Berlin', now)).toBe('2026-01-01');
		expect(today('Asia/Tokyo', now)).toBe('2026-01-02');
	});
});

describe('zoneOr', () => {
	it('takes the zone of a link only when the browser knows it', () => {
		expect(zoneOr('Asia/Tokyo', 'UTC')).toBe('Asia/Tokyo');
		expect(zoneOr('Nowhere/Town', 'UTC')).toBe('UTC');
		expect(zoneOr(null, 'UTC')).toBe('UTC');
	});
});
