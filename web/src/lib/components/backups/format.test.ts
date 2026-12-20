import { describe, expect, it } from 'vitest';
import type { MaintenanceWindow } from '#lib/api/types/backups.js';
import { scheduleLabel, windowPhase } from './format.js';

const w = (close_ms: number | null): MaintenanceWindow => ({
	open_ms: 1_000,
	close_ms,
	held: false,
	allowed: false
});

describe('windowPhase', () => {
	it.each([
		['no window', null, { phase: 'none', at: null }],
		['open without a close time', w(null), { phase: 'open', at: 1_000 }],
		['closing at a future time', w(9_000), { phase: 'closing', at: 9_000 }],
		['a close time already passed reads as open', w(4_000), { phase: 'open', at: 1_000 }]
	] as const)('S5-POL-2 %s', (_, win, want) => {
		expect(windowPhase(win, 5_000)).toEqual(want);
	});
});

// 2026-12-20 12:00 UTC: winter, so New York is UTC-5 and London is UTC+0.
const winter = Date.UTC(2026, 11, 20, 12, 0);

describe('scheduleLabel', () => {
	it.each([
		[
			'S5-SCH-1 daily with the local time',
			'0 3 * * *',
			'Europe/Moscow',
			'Daily at 03:00 UTC (06:00 your time)'
		],
		[
			'S5-SCH-1 daily in a zone at UTC has no local part',
			'0 3 * * *',
			'Europe/London',
			'Daily at 03:00 UTC'
		],
		[
			'S5-SCH-1 weekly local time on another day',
			'0 3 * * 0',
			'America/New_York',
			'Sundays at 03:00 UTC (Sat 22:00 your time)'
		],
		[
			'S5-MAI-1 the maintenance slot',
			'0 4 * * 0',
			'Asia/Tokyo',
			'Sundays at 04:00 UTC (Sun 13:00 your time)'
		],
		['S5-SCH-1 an hourly interval needs no zone', '0 */6 * * *', 'Europe/Moscow', 'Every 6 hours'],
		[
			'S5-SCH-1 other expressions keep the cron text',
			'15 2 1 * *',
			'Europe/Moscow',
			'15 2 1 * * UTC'
		]
	])('%s', (_, expr, tz, want) => {
		expect(scheduleLabel(expr, winter, tz)).toBe(want);
	});
});
