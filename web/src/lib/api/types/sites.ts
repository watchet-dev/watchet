// Stage 2 site types: docs/spec/impl/stage-2/03-api.md, "Types". Times are unix ms.

export type SiteStatus = 'unknown' | 'up' | 'down' | 'degraded' | 'paused';
export type SiteMethod = 'GET' | 'HEAD' | 'POST';
export type KeywordMode = 'contains' | 'not_contains';

/** List item: a `Site` without `body` and `headers`. */
export type SiteItem = {
	id: string;
	name: string;
	url: string;
	method: SiteMethod;
	interval_s: number;
	timeout_ms: number;
	expected_status: string;
	keyword: string;
	keyword_mode: KeywordMode;
	follow_redirects: boolean;
	tls_skip_verify: boolean;
	tags: string[];
	fail_threshold: number;
	latency_threshold_ms: number;
	check_ssl: boolean;
	/** Checked through the site's SSL target only (S12-CFG-1). */
	check_domain: boolean;
	paused: boolean;
	muted_until_ms: number | null;
	ssl_target_id: string | null;
	created: number;
	updated: number;
	status: SiteStatus;
	status_since_ms: number | null;
	last_check_ms: number | null;
	last_ok: boolean | null;
	last_latency_ms: number | null;
	last_status_code: number | null;
	last_error: string | null;
	/** Fraction 0–1, null without data. */
	uptime_24h: number | null;
};

/** Header values always come back as "••••" (S2-API-17). */
export type Site = SiteItem & { body: string; headers: Record<string, string> };

/** Writable fields of create, PATCH and the draft test (S2-API-6 adds `site_id`). */
export type SiteDraft = {
	name: string;
	url: string;
	method: SiteMethod;
	body: string;
	headers: Record<string, string>;
	interval_s: number;
	timeout_ms: number;
	expected_status: string;
	keyword: string;
	keyword_mode: KeywordMode;
	follow_redirects: boolean;
	tls_skip_verify: boolean;
	tags: string[];
	fail_threshold: number;
	latency_threshold_ms: number;
	check_ssl: boolean;
	check_domain: boolean;
	muted_until_ms: number | null;
};

export type CheckResult = {
	ts_ms: number;
	ok: boolean;
	status_code: number | null;
	latency_ms: number | null;
	error: string | null;
};

export type CheckTrigger = 'scheduled' | 'retry' | 'check_now' | 'not_counted';
export type Check = CheckResult & { trigger: CheckTrigger };

export type UptimeDay = {
	day: string;
	pct: number | null;
	avg_ms: number | null;
	partial: boolean;
};
/** Latency of one window's scheduled checks; percentiles null when no hour has a histogram yet. */
export type WindowLatency = {
	avg_ms: number;
	p50_ms: number | null;
	p95_ms: number | null;
	p99_ms: number | null;
	/** Share of the window's checks behind the percentiles, 0–1. */
	coverage: number;
};
export type UptimeWindow = 'h24' | 'd7' | 'd30' | 'd90';
export type Uptime = {
	uptime_pct: Record<UptimeWindow, number | null>;
	latency: Record<UptimeWindow, WindowLatency | null>;
	days: UptimeDay[];
};

export type LatencyRange = '1h' | '24h' | '7d' | '30d' | '90d';
export type Latency = {
	range: LatencyRange;
	step_s: number;
	ts_ms: number[];
	ms: (number | null)[];
	down: { from_ms: number; to_ms: number }[];
};

export type Sparklines = Record<string, { ts_ms: number[]; ms: (number | null)[] }>;

/** Stage 1 incident (docs/spec/impl/stage-1/03-api.md), the fields the site page shows. */
export type Incident = {
	id: string;
	source_type: string;
	source_id: string;
	source_name: string;
	kind: string;
	severity: string;
	state: 'open' | 'resolved';
	cause: string;
	last_reason: string;
	started_ms: number;
	resolved_ms: number | null;
	last_seen_ms: number;
	event_count: number;
	acked: boolean;
};
