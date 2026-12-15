import { describe, expect, it } from 'vitest';
import type { MaintenanceWindow } from '#lib/api/types/backups.js';
import { windowPhase } from './format.js';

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
