import { describe, expect, it } from 'vitest';
import type { Heartbeat } from '#lib/api/types/heartbeats.js';
import { cronPreview, emptyForm, formFromHeartbeat, toDraft, validate } from './form.js';

const beat = (over: Partial<Heartbeat>): Heartbeat => ({
	id: 'h1',
	name: 'Nightly backup',
	schedule_kind: 'period',
	period_s: 86_400,
	cron: '',
	time_zone: '',
	grace_s: 3600,
	status: 'up',
	status_since_ms: 0,
	paused: false,
	muted_until_ms: null,
	group_id: null,
	ping_url: null,
	last_ping_ms: null,
	last_ping_kind: null,
	last_duration_ms: null,
	run_started_ms: null,
	next_due_ms: null,
	deadline_ms: null,
	uptime: {},
	created: 0,
	updated: 0,
	...over
});

describe('toDraft', () => {
	it('sends only the period fields of a period schedule', () => {
		const f = {
			...emptyForm('Europe/Berlin'),
			name: '  Queue  ',
			period: 15,
			periodUnit: 'm' as const
		};
		expect(toDraft(f)).toEqual({
			name: 'Queue',
			schedule_kind: 'period',
			grace_s: 3600,
			group_id: null,
			period_s: 900
		});
	});

	it('sends only the cron fields of a cron schedule', () => {
		const f = {
			...emptyForm('Europe/Berlin'),
			name: 'Backup',
			kind: 'cron' as const,
			cron: ' 30 2 * * 1 ',
			grace: 2,
			graceUnit: 'h' as const
		};
		expect(toDraft(f)).toEqual({
			name: 'Backup',
			schedule_kind: 'cron',
			grace_s: 7200,
			group_id: null,
			cron: '30 2 * * 1',
			time_zone: 'Europe/Berlin'
		});
	});
});

describe('formFromHeartbeat', () => {
	it('reads a period and a grace in their largest whole units', () => {
		const f = formFromHeartbeat(beat({ period_s: 5400, grace_s: 172_800 }), 'UTC');
		expect([f.kind, f.period, f.periodUnit, f.grace, f.graceUnit, f.cron, f.tz]).toEqual([
			'period',
			90,
			'm',
			2,
			'd',
			'0 3 * * *',
			'UTC'
		]);
	});

	it('keeps the cron and zone of a cron heartbeat and a default period for a switch', () => {
		const f = formFromHeartbeat(
			beat({ schedule_kind: 'cron', period_s: 0, cron: '*/5 * * * *', time_zone: 'Asia/Tokyo' }),
			'UTC'
		);
		expect([f.kind, f.cron, f.tz, f.period, f.periodUnit]).toEqual([
			'cron',
			'*/5 * * * *',
			'Asia/Tokyo',
			1,
			'd'
		]);
	});
});

describe('validate', () => {
	const base = { ...emptyForm('UTC'), name: 'Job' };

	it.each([
		['a valid period form', base, {}],
		['an empty name', { ...base, name: ' ' }, { name: 'required' }],
		[
			'a period under a minute',
			{ ...base, period: 0.5, periodUnit: 'm' as const },
			{ period_s: 'out_of_range' }
		],
		[
			'a period over 31 days',
			{ ...base, period: 32, periodUnit: 'd' as const },
			{ period_s: 'out_of_range' }
		],
		['an empty period', { ...base, period: null }, { period_s: 'out_of_range' }],
		['an empty grace', { ...base, grace: null }, { grace_s: 'out_of_range' }],
		['exactly 31 days', { ...base, period: 31, periodUnit: 'd' as const }, {}],
		[
			'a cron form without expression and zone',
			{ ...base, kind: 'cron' as const, cron: '', tz: '', period: null },
			{ cron: 'required', time_zone: 'required' }
		]
	])('%s', (_, form, want) => {
		expect(validate(form)).toEqual(want);
	});
});

describe('cronPreview', () => {
	it('lists the next three runs in the zone', () => {
		const now = Date.UTC(2026, 11, 16, 10, 0);
		expect(cronPreview('0 3 * * *', 'Europe/Berlin', now)).toEqual([
			Date.UTC(2026, 11, 17, 2, 0),
			Date.UTC(2026, 11, 18, 2, 0),
			Date.UTC(2026, 11, 19, 2, 0)
		]);
	});

	it.each([
		['an unknown zone', '0 3 * * *', 'Mars/Olympus'],
		['an unreadable expression', 'every night', 'UTC']
	])('gives no runs for %s', (_, expr, tz) => {
		expect(cronPreview(expr, tz, 0)).toEqual([]);
	});
});

describe('group', () => {
	it('S17-UI-2 sends the chosen group, and null for no group', () => {
		expect(toDraft({ ...emptyForm('UTC'), name: 'a', group_id: 'g1' }).group_id).toBe('g1');
		expect(toDraft({ ...emptyForm('UTC'), name: 'a' }).group_id).toBeNull();
	});

	it('S17-UI-2 starts the edit form from the stored group', () => {
		expect(formFromHeartbeat(beat({ group_id: 'g1' }), 'UTC').group_id).toBe('g1');
		expect(formFromHeartbeat(beat({ group_id: null }), 'UTC').group_id).toBe('');
	});
});
