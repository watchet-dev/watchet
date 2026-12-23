import { describe, expect, it } from 'vitest';
import type { MaintenanceRun, MaintenanceWindow } from '#lib/api/types/maintenance.js';
import {
	coveredUntil,
	durationOf,
	emptyForm,
	formFromWindow,
	requestIds,
	toDraft,
	validate
} from './form.js';

const base = () => ({ ...emptyForm('Europe/Berlin', '2026-03-05T03:00'), name: 'Nightly' });

describe('window form', () => {
	it('sends only the fields of its repetition and scope', () => {
		const f = {
			...base(),
			weekdays: [5, 1],
			until: '2026-04-01',
			items: [{ type: 'site' as const, id: 's', name: 'Shop' }]
		};
		expect(toDraft(f)).toMatchObject({ weekdays: [], until: null, all: true, items: [] });
		expect(toDraft({ ...f, repeat: 'weekly', all: false })).toMatchObject({
			weekdays: [1, 5],
			until: '2026-04-01',
			items: [{ type: 'site', id: 's' }]
		});
	});

	it('reads the length from hours and minutes', () => {
		expect(durationOf({ hours: '1', minutes: '30' })).toBe(90);
		expect(durationOf({ hours: '', minutes: '5' })).toBe(5);
		expect(durationOf({ hours: 'x', minutes: '5' })).toBeNull();
	});

	it('refuses what the hub would refuse', () => {
		expect(validate(base())).toEqual({});
		expect(validate({ ...base(), name: ' ', hours: '0', all: false })).toEqual({
			name: 'required',
			duration_min: 'out_of_range',
			items: 'required'
		});
		expect(validate({ ...base(), repeat: 'weekly' })).toEqual({ weekdays: 'required' });
		expect(validate({ ...base(), repeat: 'daily', hours: '25' })).toEqual({
			duration_min: 'out_of_range'
		});
	});

	it('edits a window without changing it', () => {
		const w: MaintenanceWindow = {
			id: 'w',
			name: 'Nightly',
			repeat: 'weekly',
			start: '2026-03-05T03:00',
			time_zone: 'UTC',
			duration_min: 95,
			weekdays: [1, 3],
			until: null,
			all: false,
			items: [{ type: 'group', id: 'g', name: 'Client' }],
			next_start_ms: 1,
			created: 0,
			updated: 0
		};
		expect(toDraft(formFromWindow(w))).toEqual({
			name: 'Nightly',
			repeat: 'weekly',
			start: '2026-03-05T03:00',
			time_zone: 'UTC',
			duration_min: 95,
			weekdays: [1, 3],
			until: null,
			all: false,
			items: [{ type: 'group', id: 'g' }]
		});
	});
});

describe('coveredUntil', () => {
	const run = (end_ms: number, extra: Partial<MaintenanceRun>): MaintenanceRun => ({
		id: String(end_ms),
		window_id: 'w',
		name: 'W',
		all: false,
		start_ms: 0,
		end_ms,
		...extra
	});

	it('takes the latest end of the runs over the object or the whole workspace', () => {
		const runs = [run(10, { all: true }), run(20, { items: [{ type: 'site', id: 's' }] })];
		expect(coveredUntil(runs, 'site', 's')).toBe(20);
		expect(coveredUntil(runs, 'site', 'other')).toBe(10);
		expect(coveredUntil(runs.slice(1), 'server', 's')).toBeNull();
	});
});

describe('requestIds', () => {
	it('S20-API-3 keeps the id of a repeated send and changes it with the draft', () => {
		const ridOf = requestIds();
		const first = ridOf({ minutes: 30 });
		expect(first).toMatch(/^[A-Za-z0-9._-]{1,64}$/);
		expect(ridOf({ minutes: 30 })).toBe(first);
		expect(ridOf({ minutes: 120 })).not.toBe(first);
	});
});
