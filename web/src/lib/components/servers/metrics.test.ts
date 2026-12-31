import { describe, expect, it } from 'vitest';
import type { AlertRule, LatestSample, LiveItem } from '#lib/api/types/servers.js';
import {
	attentionReasons,
	daysToFull,
	effectiveRules,
	growth,
	matchServer,
	needsAttention,
	offlineAfter,
	swapReason,
	tabFrom,
	tabsOf
} from './metrics.js';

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

describe('attentionReasons with a wrong clock', () => {
	const tr = (key: string, p?: Record<string, string | number>) => `${key} ${p?.d ?? ''}`.trim();
	const live = (clock_skew_s: number | null): LiveItem => ({
		status: 'online',
		status_since_ms: 1,
		last_sample_ms: 1,
		offline_after_s: 90,
		received_ms: null,
		clock_skew_s,
		cpu: null,
		mem_pct: null,
		disk_max_pct: null,
		cpu_temp: null,
		disk_temp_max: null,
		load1: null,
		cores: null,
		uptime_s: null,
		containers: null
	});

	it('names a clock ahead of or behind the hub', () => {
		expect(attentionReasons(live(7200), null, tr)).toEqual(['servers.reason.clock_ahead 2h']);
		expect(attentionReasons(live(-172_800), null, tr)).toEqual(['servers.reason.clock_behind 2d']);
		expect(needsAttention(live(-172_800), null)).toBe(true);
	});
	it('says nothing when the hub accepts the samples', () => {
		expect(attentionReasons(live(null), null, tr)).toEqual([]);
		expect(needsAttention(live(null), null)).toBe(false);
	});
});

describe('offlineAfter', () => {
	it.each([
		[30, 10, 90],
		[120, 10, 360],
		[30, 60, 180]
	])('send every %d s, sample every %d s → %d s', (send, sample, want) => {
		expect(offlineAfter(send, sample)).toBe(want);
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

describe('attention for temperatures', () => {
	const tr = (key: string, p?: Record<string, string | number>) => `${key} ${p?.v ?? ''}`.trim();
	const live = (cpu_temp: number | null, disk_temp_max: number | null) =>
		({ status: 'online', clock_skew_s: null, cpu_temp, disk_temp_max }) as LiveItem;
	it('names the CPU and the disks over their default thresholds', () => {
		expect(attentionReasons(live(84.2, 71), null, tr)).toEqual([
			'servers.reason.cpu_temp 84',
			'servers.reason.disk_temp 71'
		]);
		expect(needsAttention(live(null, 71), null)).toBe(true);
	});
	it('leaves out temperatures at the threshold and servers without sensors', () => {
		expect(attentionReasons(live(80, 70), null, tr)).toEqual([]);
		expect(needsAttention(live(null, null), null)).toBe(false);
	});
});

describe('disk forecast', () => {
	const hours = (n: number, perHour: number) => ({
		ts: Array.from({ length: n + 1 }, (_, i) => i * 3_600_000),
		used: Array.from({ length: n + 1 }, (_, i) => 1000 + i * perHour)
	});
	it.each([
		['two points of a new server', 1, null, null],
		['almost a day', 23, null, null],
		['a day', 24, 240, null],
		['almost three days', 71, 240, null],
		['three days', 72, 240, 4]
	])('%s', (_, n, perDay, full) => {
		const h = hours(n, 10);
		const g = growth(h.ts, h.used);
		expect(g && Math.round(g.perDay)).toBe(perDay);
		expect(daysToFull(1000, g)).toBe(full);
	});
	it('counts the days between the points that have a value', () => {
		const h = hours(72, 10);
		const late = h.used.map((v, i) => (i < 60 ? null : v));
		expect(growth(h.ts, late)).toBeNull();
		expect(growth([], [])).toBeNull();
	});
	it('never fills a disk that shrinks', () => {
		const h = hours(72, -10);
		expect(daysToFull(1000, growth(h.ts, h.used))).toBeNull();
	});
});

const none = { thresholds: false, settings: false };

describe('tabsOf', () => {
	it('shows thresholds to members who manage alerts and settings to those who manage servers', () => {
		expect(tabsOf(false, { thresholds: true, settings: false })).toContain('thresholds');
		expect(tabsOf(false, { thresholds: true, settings: false })).not.toContain('settings');
		expect(tabsOf(false, { thresholds: false, settings: true })).toContain('settings');
		expect(tabsOf(false, { thresholds: false, settings: true })).not.toContain('thresholds');
	});
});

describe('tabFrom', () => {
	it('opens the tab a link asks for', () => {
		expect(tabFrom('commands', tabsOf(false, none))).toBe('commands');
	});

	it('falls back to the overview for a missing, unknown or hidden tab', () => {
		const observer = tabsOf(false, none);
		for (const asked of [null, 'nope', 'settings', 'thresholds', 'containers'])
			expect(tabFrom(asked, observer)).toBe('overview');
		expect(tabFrom('settings', tabsOf(false, { thresholds: true, settings: true }))).toBe(
			'settings'
		);
		expect(tabFrom('containers', tabsOf(true, none))).toBe('containers');
	});
});
