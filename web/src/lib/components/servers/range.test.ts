import { describe, expect, it } from 'vitest';
import type { Series } from '#lib/api/types/servers.js';
import { bounds, diskRes, isLive, metricsQuery, parseCustom, type View } from './range.js';

const H = 3_600_000;
const NOW = 1_800_000_000_000;
const view = (v: Partial<View>): View => ({ range: '24h', from: 0, to: 0, res: 'auto', ...v });
const raw = (ts: number[]): Series => ({ res: 'raw', step_s: 10, ts_ms: ts, series: {} });

describe('bounds', () => {
	it('ends a preset at now', () => {
		expect(bounds(view({ range: '7d' }), NOW)).toEqual({ from: NOW - 7 * 24 * H, to: NOW });
	});
	it('keeps a custom span fixed', () => {
		expect(bounds(view({ range: 'custom', from: 5, to: 9 }), NOW)).toEqual({ from: 5, to: 9 });
	});
});

describe('isLive', () => {
	it('is the 1 h preset on raw samples only', () => {
		expect(isLive(view({ range: '1h' }))).toBe(true);
		expect(isLive(view({ range: '1h', res: 'raw' }))).toBe(true);
		expect(isLive(view({ range: '1h', res: '1m' }))).toBe(false);
		expect(isLive(view({ range: '24h' }))).toBe(false);
		expect(isLive(view({ range: 'custom', from: NOW - H, to: NOW }))).toBe(false);
	});
});

it('reads disk history from a tier, never raw', () => {
	expect(diskRes('raw')).toBe('auto');
	expect(diskRes('1m')).toBe('1m');
	expect(diskRes('auto')).toBe('auto');
});

describe('metricsQuery', () => {
	const fields = ['cpu', 'uptime_s'];
	it('reads the whole window at the chosen resolution', () => {
		const q = metricsQuery(view({ range: '7d', res: '1h' }), NOW, fields);
		expect(q).toEqual({
			append: false,
			from: NOW - 7 * 24 * H,
			query: { from: NOW - 7 * 24 * H, to: NOW, res: '1h', fields: 'cpu,uptime_s' }
		});
	});
	it('appends raw points after the last one in live mode', () => {
		const q = metricsQuery(view({ range: '1h' }), NOW, fields, raw([NOW - 20_000, NOW - 10_000]));
		expect(q).toEqual({
			append: true,
			from: NOW - H,
			query: { from: NOW - 9_999, to: NOW, res: 'raw', fields: 'cpu,uptime_s' }
		});
	});
	it('reloads the window when the previous read was not raw', () => {
		const prev: Series = { ...raw([NOW - 60_000]), res: '1m' };
		expect(metricsQuery(view({ range: '1h' }), NOW, fields, prev).append).toBe(false);
	});
	it('never appends outside live mode', () => {
		const prev = raw([NOW - 10_000]);
		expect(metricsQuery(view({ range: '24h', res: 'raw' }), NOW, fields, prev).append).toBe(false);
	});
});

describe('parseCustom', () => {
	it('S0-APP-6 reads datetime-local values in the zone of the account, over a clock change', () => {
		expect(parseCustom('2026-10-24T10:00', '2026-10-25T10:00', null, 'Europe/Berlin')).toEqual({
			from: Date.UTC(2026, 9, 24, 8),
			to: Date.UTC(2026, 9, 25, 9)
		});
	});
	it('S0-APP-6 keeps the exact span of untouched inputs', () => {
		const was = { from: Date.UTC(2026, 9, 25, 0, 30, 15), to: Date.UTC(2026, 9, 25, 1, 30, 45) };
		expect(parseCustom('2026-10-25T02:30', '2026-10-25T02:30', was, 'Europe/Berlin')).toEqual(was);
	});
	it('rejects an empty or broken value', () => {
		expect(parseCustom('', '2026-12-02T10:00')).toEqual({ error: 'invalid' });
		expect(parseCustom('2026-12-01T10:00', 'x')).toEqual({ error: 'invalid' });
	});
	it('rejects an end not after the start', () => {
		expect(parseCustom('2026-12-01T10:00', '2026-12-01T10:00')).toEqual({ error: 'order' });
	});
	it('rejects a span over the hub limit of 400 days', () => {
		expect(parseCustom('2025-01-01T00:00', '2026-03-01T00:00')).toEqual({ error: 'span' });
		expect(parseCustom('2025-01-01T00:00', '2025-12-01T00:00')).not.toHaveProperty('error');
	});
});
