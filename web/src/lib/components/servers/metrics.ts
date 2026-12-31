// Pure logic of the servers screens: effective thresholds, "needs attention", ordering, disk growth
// and the live-mode append of metric series.
import type {
	AlertRule,
	HostInfo,
	Latest,
	LatestDisk,
	LatestSample,
	LiveItem,
	MetricField,
	Series,
	Server,
	ServerAlertKind
} from '#lib/api/types/servers.js';
import { duration } from './format.js';
import { hottest } from './temperature.js';

export const SERVER_KINDS: ServerAlertKind[] = [
	'server_offline',
	'cpu',
	'mem',
	'swap',
	'disk',
	'load',
	'cpu_temp',
	'disk_temp',
	'container_down'
];

/** Default threshold and duration of each alert kind, used until the rules list has loaded. */
export const KIND_DEFAULTS: Record<ServerAlertKind, { threshold: number; duration_s: number }> = {
	server_offline: { threshold: 0, duration_s: 0 },
	cpu: { threshold: 90, duration_s: 300 },
	mem: { threshold: 90, duration_s: 300 },
	swap: { threshold: 50, duration_s: 600 },
	disk: { threshold: 90, duration_s: 0 },
	load: { threshold: 2, duration_s: 300 },
	cpu_temp: { threshold: 80, duration_s: 300 },
	disk_temp: { threshold: 70, duration_s: 300 },
	container_down: { threshold: 0, duration_s: 120 }
};

export type Effective = { rule: AlertRule | null; global: AlertRule | null; override: boolean };

/** The rule that applies to one server per kind: its override, else the workspace's global rule. */
export function effectiveRules(rules: AlertRule[], serverId: string) {
	const out = {} as Record<ServerAlertKind, Effective>;
	for (const kind of SERVER_KINDS) {
		const own = rules.find(
			(r) => r.kind === kind && r.target_type === 'server' && r.target_id === serverId
		);
		const global = rules.find((r) => r.kind === kind && r.global && r.target_id === '') ?? null;
		out[kind] = { rule: own ?? global, global, override: !!own };
	}
	return out;
}

/** Threshold of a kind for a server, or null when the rule is off. */
export function limit(eff: Record<ServerAlertKind, Effective> | null, kind: ServerAlertKind) {
	const r = eff?.[kind].rule;
	if (!r) return KIND_DEFAULTS[kind].threshold;
	return r.enabled ? r.threshold : null;
}

export const over = (v: number | null | undefined, lim: number | null) =>
	v != null && lim != null && v > lim;

/** Seconds without data after which a server is offline: the agent sends no more often than it samples (S3-CFG-3). */
export const offlineAfter = (send: number, sample: number) =>
	Math.max(90, 3 * Math.max(send, sample));

/** Offline, a wrong clock, a metric over its threshold, or a container down. */
export function needsAttention(
	l: LiveItem | undefined,
	eff: Record<ServerAlertKind, Effective> | null
) {
	if (!l) return false;
	if (l.status === 'offline') return true;
	if (l.status !== 'online') return false;
	const loadLim = limit(eff, 'load');
	return (
		l.clock_skew_s != null ||
		over(l.cpu, limit(eff, 'cpu')) ||
		over(l.mem_pct, limit(eff, 'mem')) ||
		over(l.disk_max_pct, limit(eff, 'disk')) ||
		over(l.load1, loadLim != null && l.cores ? loadLim * l.cores : null) ||
		over(l.cpu_temp, limit(eff, 'cpu_temp')) ||
		over(l.disk_temp_max, limit(eff, 'disk_temp')) ||
		(l.containers?.down ?? 0) > 0
	);
}

/** Needs attention first (offline before warnings), then by name. */
export function sortServers(
	list: Server[],
	live: Record<string, LiveItem>,
	attention: (s: Server) => boolean
) {
	const rank = (s: Server) =>
		live[s.id]?.status === 'offline' ? 0 : attention(s) ? 1 : s.status === 'pending' ? 3 : 2;
	return [...list].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
}

/** Days of history a disk needs for its growth, and for the day it is full: a new server fills in its first hours. */
const GROWTH_DAYS = 1;
const FULL_DAYS = 3;

/**
 * Bytes per day from a least-squares slope of `used` over time, and the days between its first and last point; null
 * with less than a day of history.
 */
export function growth(
	ts: number[],
	used: (number | null)[]
): { perDay: number; days: number } | null {
	const pts: [number, number][] = [];
	ts.forEach((x, i) => {
		const y = used[i];
		if (y != null) pts.push([x / 86_400_000, y]);
	});
	const days = pts.length ? pts[pts.length - 1][0] - pts[0][0] : 0;
	if (days < GROWTH_DAYS) return null;
	const mx = pts.reduce((a, p) => a + p[0], 0) / pts.length;
	const my = pts.reduce((a, p) => a + p[1], 0) / pts.length;
	let num = 0;
	let den = 0;
	for (const [x, y] of pts) {
		num += (x - mx) * (y - my);
		den += (x - mx) ** 2;
	}
	return { perDay: num / den, days };
}

/** Whole days until a disk is full, or null when it is not growing or has less than 3 days of history. */
export const daysToFull = (avail: number, g: { perDay: number; days: number } | null) =>
	g && g.perDay > 0 && g.days >= FULL_DAYS ? Math.floor(avail / g.perDay) : null;

/**
 * Live mode: appends the points of `next` newer than `prev`'s last point, inserts a null point
 * across a gap over 2 × step (S3-API-6), and drops points older than `from`.
 */
export function appendSeries(prev: Series, next: Series, from: number): Series {
	const fields = Object.keys(prev.series) as MetricField[];
	const ts = [...prev.ts_ms];
	const series = Object.fromEntries(fields.map((f) => [f, [...(prev.series[f] ?? [])]])) as Record<
		MetricField,
		(number | null)[]
	>;
	const step = prev.step_s * 1000;
	next.ts_ms.forEach((t, i) => {
		const last = ts.at(-1);
		if (last != null && t <= last) return;
		if (last != null && t - last > 2 * step) {
			ts.push(last + step);
			for (const f of fields) series[f].push(null);
		}
		ts.push(t);
		for (const f of fields) series[f].push(next.series[f]?.[i] ?? null);
	});
	const cut = ts.findIndex((t) => t >= from);
	const start = cut < 0 ? ts.length : cut;
	return {
		...prev,
		ts_ms: ts.slice(start),
		series: Object.fromEntries(fields.map((f) => [f, series[f].slice(start)]))
	};
}

/** Short reasons a server needs attention, for the list row and the page badge. */
export function attentionReasons(
	l: LiveItem | undefined,
	eff: Record<ServerAlertKind, Effective> | null,
	tr: (key: string, p?: Record<string, string | number>) => string
): string[] {
	if (!l || l.status !== 'online') return [];
	const out: string[] = [];
	const r = (v: number | null) => Math.round(v ?? 0);
	if (l.clock_skew_s != null) {
		const side = l.clock_skew_s > 0 ? 'ahead' : 'behind';
		out.push(tr(`servers.reason.clock_${side}`, { d: duration(Math.abs(l.clock_skew_s), 1) }));
	}
	if (over(l.cpu, limit(eff, 'cpu'))) out.push(tr('servers.reason.cpu', { v: r(l.cpu) }));
	if (over(l.mem_pct, limit(eff, 'mem'))) out.push(tr('servers.reason.mem', { v: r(l.mem_pct) }));
	if (over(l.disk_max_pct, limit(eff, 'disk')))
		out.push(tr('servers.reason.disk', { v: r(l.disk_max_pct) }));
	const loadLim = limit(eff, 'load');
	if (over(l.load1, loadLim != null && l.cores ? loadLim * l.cores : null))
		out.push(tr('servers.reason.load', { v: (l.load1 ?? 0).toFixed(2) }));
	if (over(l.cpu_temp, limit(eff, 'cpu_temp')))
		out.push(tr('servers.reason.cpu_temp', { v: r(l.cpu_temp) }));
	if (over(l.disk_temp_max, limit(eff, 'disk_temp')))
		out.push(tr('servers.reason.disk_temp', { v: r(l.disk_temp_max) }));
	if ((l.containers?.down ?? 0) > 0)
		out.push(tr('servers.reason.containers', { n: l.containers?.down ?? 0 }));
	return out;
}

/** Swap use over the `swap` threshold, for the server page (the list's live values carry no swap). */
export function swapReason(
	s: LatestSample | null,
	eff: Record<ServerAlertKind, Effective> | null,
	tr: (key: string, p?: Record<string, string | number>) => string
): string[] {
	if (!s || s.swap.total <= 0 || !over(s.swap.pct, limit(eff, 'swap'))) return [];
	return [tr('servers.reason.swap', { v: Math.round(s.swap.pct) })];
}

/** The list filter: the text in the name, the hostname or a tag, case-insensitive. */
export function matchServer(
	s: Pick<Server, 'name' | 'tags'> & { host_info: Pick<HostInfo, 'hostname'> | null },
	q: string
): boolean {
	const needle = q.trim().toLowerCase();
	if (!needle) return true;
	const hay = [s.name, s.host_info?.hostname ?? '', ...s.tags];
	return hay.some((x) => x.toLowerCase().includes(needle));
}

export type Summary = {
	total: number;
	online: number;
	offline: number;
	pending: number;
	avgCpu: number | null;
	fullest: { pct: number; name: string } | null;
	current: number;
	outdated: number;
};

/** Numbers for the stat tiles above the server list. */
export function summarize(list: Server[], live: Record<string, LiveItem>): Summary {
	const s: Summary = {
		total: list.length,
		online: 0,
		offline: 0,
		pending: 0,
		avgCpu: null,
		fullest: null,
		current: 0,
		outdated: 0
	};
	const cpus: number[] = [];
	for (const srv of list) {
		const l = live[srv.id];
		const st = l?.status ?? srv.status;
		s[st]++;
		if (srv.outdated) s.outdated++;
		else if (srv.agent_version) s.current++;
		if (st !== 'online' || !l) continue;
		if (l.cpu != null) cpus.push(l.cpu);
		if (l.disk_max_pct != null && (!s.fullest || l.disk_max_pct > s.fullest.pct))
			s.fullest = { pct: l.disk_max_pct, name: srv.name };
	}
	if (cpus.length) s.avgCpu = cpus.reduce((a, b) => a + b, 0) / cpus.length;
	return s;
}

/** Agent default for `mounts_exclude`. */
export const DEFAULT_MOUNTS_EXCLUDE = ['/boot', '/boot/*', '/snap/*'];

/** "a, b,,c " → ["a", "b", "c"], duplicates dropped. */
export const parseList = (s: string) => [
	...new Set(
		s
			.split(',')
			.map((x) => x.trim())
			.filter(Boolean)
	)
];

export const listText = (xs: string[]) => xs.join(', ');

export type Range = '1h' | '24h' | '7d' | '30d' | '1y';
export const RANGES: Range[] = ['1h', '24h', '7d', '30d', '1y'];
export const RANGE_MS: Record<Range, number> = {
	'1h': 3_600_000,
	'24h': 86_400_000,
	'7d': 7 * 86_400_000,
	'30d': 30 * 86_400_000,
	'1y': 365 * 86_400_000
};

/** Windows of the list's CPU sparkline in minutes (S3-API-2 takes 10–1440), with their range label. */
export const SPARK_WINDOWS = { 60: '1h', 360: '6h', 1440: '24h' } as const;
export type SparkWindow = keyof typeof SPARK_WINDOWS;

/** The list's live shape built from `latest`, so the server page reuses the same attention rules. */
export function liveFromLatest(l: Latest, cores: number | null): LiveItem {
	const s = l.sample;
	const fullest = fullestDisk(l.disks);
	return {
		status: l.status,
		status_since_ms: l.status_since_ms,
		last_sample_ms: l.last_sample_ms,
		offline_after_s: l.offline_after_s,
		received_ms: l.received_ms,
		clock_skew_s: l.clock_skew_s,
		cpu: s?.cpu ?? null,
		mem_pct: s?.mem.pct ?? null,
		disk_max_pct: fullest?.pct ?? null,
		load1: s?.load[0] ?? null,
		cores,
		uptime_s: s?.uptime_s ?? null,
		cpu_temp: hottest(l.temps, 'cpu'),
		disk_temp_max: hottest(l.temps, 'disk'),
		containers: l.docker
			? {
					running: l.containers.filter((c) => c.state === 'running').length,
					down: l.containers.filter((c) => c.down_since_ms != null).length
				}
			: null
	};
}

export const fullestDisk = (disks: LatestDisk[]) =>
	disks.reduce<LatestDisk | null>((a, d) => (!a || d.pct > a.pct ? d : a), null);

export type Tab =
	'overview' | 'containers' | 'disks' | 'incidents' | 'commands' | 'thresholds' | 'settings';

/** The tabs of the server page: thresholds are alert rules (`alerts.manage`), settings belong to `servers.manage`. */
export const tabsOf = (docker: boolean, can: { thresholds: boolean; settings: boolean }): Tab[] => [
	'overview',
	...(docker ? (['containers'] as const) : []),
	'disks',
	'incidents',
	'commands',
	...(can.thresholds ? (['thresholds'] as const) : []),
	...(can.settings ? (['settings'] as const) : [])
];

/** The tab `?tab=` asks for, or the overview when it is missing or not among `tabs`. */
export const tabFrom = (asked: string | null, tabs: Tab[]): Tab =>
	tabs.find((x) => x === asked) ?? 'overview';
