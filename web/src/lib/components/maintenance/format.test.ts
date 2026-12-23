import { describe, expect, it } from 'vitest';
import type { MaintenanceWindow } from '#lib/api/types/maintenance.js';
import { coversText, lengthText, nextHour, whenText } from './format.js';

/** Some runtimes put a narrow space before AM and PM. */
const when = (w: MaintenanceWindow) => whenText(w).replaceAll('\u202f', ' ');

const base: MaintenanceWindow = {
	id: 'w1',
	name: 'Updates',
	repeat: 'weekly',
	start: '2026-12-01T22:30',
	time_zone: 'Europe/Berlin',
	duration_min: 90,
	weekdays: [2, 4],
	until: null,
	all: true,
	items: [],
	public_text: '',
	next_start_ms: null,
	created: 0,
	updated: 0
};

describe('maintenance texts', () => {
	it('writes a length in hours and minutes', () => {
		expect([45, 120, 90].map(lengthText)).toEqual(['45 min', '2 h', '1 h 30 min']);
	});

	it('writes when a window repeats', () => {
		expect(when(base)).toBe('Tue, Thu at 10:30 PM');
		expect(when({ ...base, repeat: 'monthly' })).toBe('Day 1 of every month at 10:30 PM');
		expect(when({ ...base, repeat: 'daily', until: '2026-12-31' })).toBe(
			'Every day at 10:30 PM, until Dec 31, 2026'
		);
	});

	it('names three objects and counts the rest', () => {
		const items = ['a', 'b', 'c', 'd', 'e'].map((id) => ({ id, name: id.toUpperCase() }));
		expect(coversText(false, items)).toBe('A, B, C and 2 more');
		expect(coversText(false, items.slice(0, 2))).toBe('A, B');
	});
});

describe('nextHour', () => {
	it('is the next full hour on the clock of the zone', () => {
		const now = Date.UTC(2026, 11, 1, 22, 15);
		expect(nextHour('UTC', now)).toBe('2026-12-01T23:00');
		expect(nextHour('Europe/Berlin', now)).toBe('2026-12-02T00:00');
	});
});
