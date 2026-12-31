import { describe, expect, it } from 'vitest';
import type { SSLTarget } from '#lib/api/types/ssl.js';
import { sslTone, validWarnDays } from './state.js';

describe('warning days of a certificate', () => {
	it.each([
		['the common days', null, 20, 'ok'],
		['more days of its own', 30, 20, 'warning'],
		['fewer days of its own', 7, 10, 'ok'],
		['the common critical threshold', 7, 3, 'danger']
	])('S23-WRN-3 colors the days left by %s', (_, warn_days, days_left, tone) => {
		const target = { state: 'ok', days_left, warn_days } as SSLTarget;
		expect(sslTone(target, 14, 3)).toBe(tone);
	});

	it('S23-WRN-1 takes whole days above the critical threshold, up to a year', () => {
		expect([4, 365].every((n) => validWarnDays(n, 3))).toBe(true);
		expect([3, 366, 4.5].some((n) => validWarnDays(n, 3))).toBe(false);
	});
});
