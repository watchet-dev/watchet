import { describe, expect, it } from 'vitest';
import type { AlertRule, LatestSample } from '#lib/api/types/servers.js';
import { effectiveRules, matchServer, swapReason } from './metrics.js';

describe('matchServer', () => {
	const s = { name: 'Web-1', tags: ['prod', 'eu-west'], host_info: { hostname: 'web1.example' } };
	it.each([
		['', true],
		['  ', true],
		['web-', true],
		['EXAMPLE', true],
		['prod', true],
		['eu', true],
		['staging', false]
	])('%j → %s', (q, hit) => {
		expect(matchServer(s, q)).toBe(hit);
	});
	it('matches a server without host info by name and tags', () => {
		expect(matchServer({ name: 'db', tags: ['pg'], host_info: null }, 'pg')).toBe(true);
	});
});

describe('swapReason', () => {
	const tr = (key: string, p?: Record<string, string | number>) => `${key} ${p?.v ?? ''}`;
	const sample = (used: number, total: number, pct: number): LatestSample => ({
		ts_ms: 0,
		cpu: 0,
		load: [0, 0, 0],
		mem: { used: 0, total: 0, cached: 0, pct: 0 },
		swap: { used, total, pct },
		net: { rx: 0, tx: 0 },
		diskio: { read: 0, write: 0 },
		uptime_s: 0
	});
	const rule = (enabled: boolean, threshold: number): AlertRule => ({
		id: 'r1',
		name: '',
		kind: 'swap',
		target_type: 'server',
		target_id: '',
		threshold,
		duration_s: 600,
		repeat_s: 0,
		enabled,
		global: true,
		mandatory: false,
		channel_ids: [],
		created: 0,
		updated: 0
	});
	const eff = (enabled: boolean, threshold: number) =>
		effectiveRules([rule(enabled, threshold)], 's1');

	it('names swap use over an enabled threshold', () => {
		expect(swapReason(sample(700, 1000, 70.4), eff(true, 50), tr)).toEqual([
			'servers.reason.swap 70'
		]);
	});
	it('says nothing at or under the threshold, with the rule off, or without swap', () => {
		expect(swapReason(sample(500, 1000, 50), eff(true, 50), tr)).toEqual([]);
		expect(swapReason(sample(900, 1000, 90), eff(false, 50), tr)).toEqual([]);
		expect(swapReason(sample(0, 0, 0), eff(true, 0), tr)).toEqual([]);
		expect(swapReason(null, eff(true, 50), tr)).toEqual([]);
	});
});
