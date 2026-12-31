// Stage 2 site types: docs/spec/impl/stage-2/03-api.md, "Types", with the check types of
// docs/spec/impl/stage-11/00-tcp-ping.md and docs/spec/impl/stage-22/00-dns-check.md. Times are unix ms.

/** An HTTP check, a TCP connect check, an ICMP echo check (S11-API-1) or a DNS record check (S22-API-1). */
export type SiteType = 'http' | 'tcp' | 'ping' | 'dns';
export type DnsType = 'A' | 'AAAA' | 'CNAME' | 'MX' | 'TXT' | 'NS' | 'CAA';
/** Exactly the expected records, at least them, or no record at all (S22-CMP-1). */
export type DnsMode = 'exact' | 'contains' | 'absent';
export type SiteStatus = 'unknown' | 'up' | 'down' | 'degraded' | 'paused';
export type SiteMethod = 'GET' | 'HEAD' | 'POST';
export type KeywordMode = 'contains' | 'not_contains';
export type ConditionSource = 'json' | 'header' | 'body';
export type ConditionOp =
	| 'equals'
	| 'not_equals'
	| 'contains'
	| 'not_contains'
	| 'exists'
	| 'not_exists'
	| 'greater'
	| 'less';
/** A rule for the response; `name` is a path in the JSON answer or a header, empty for the body. */
export type Condition = { source: ConditionSource; name: string; op: ConditionOp; value: string };

/** List item: a `Site` without `body` and `headers`. */
export type SiteItem = {
	id: string;
	name: string;
	type: SiteType;
	/** Target of a TCP or ping check, the name a DNS check asks for, "" for HTTP. */
	host: string;
	/** Port of a TCP check, null for the others. */
	port: number | null;
	/** "" for every type but HTTP. */
	url: string;
	/** "" for every type but DNS, like `dns_mode`. */
	dns_type: DnsType | '';
	dns_mode: DnsMode | '';
	dns_records: string[];
	/** "" for the hub's own resolver. */
	dns_server: string;
	method: SiteMethod;
	interval_s: number;
	timeout_ms: number;
	expected_status: string;
	keyword: string;
	keyword_mode: KeywordMode;
	/** In the order they are checked; all must hold (S23-VAL-1). */
	conditions: Condition[];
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
	/** The group the site is in (stage 17), null without one. */
	group_id: string | null;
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

/** Header values always come back as "••••" (S2-API-17); `body` is null without `sites.manage` (S2-API-20). */
export type Site = SiteItem & { body: string | null; headers: Record<string, string> };

/** Writable fields every check type shares. */
type SharedDraft = {
	name: string;
	interval_s: number;
	timeout_ms: number;
	tags: string[];
	fail_threshold: number;
	latency_threshold_ms: number;
	muted_until_ms: number | null;
	group_id: string | null;
};

/** A TCP or ping check: no HTTP fields (S11-VAL-3), a port only for TCP (S11-VAL-2). */
export type RawDraft = SharedDraft & { type: 'tcp' | 'ping'; host: string; port?: number };

/** A DNS check: no port and no HTTP fields (S22-VAL-5). */
export type DnsDraft = SharedDraft & {
	type: 'dns';
	host: string;
	dns_type: DnsType;
	dns_mode: DnsMode;
	dns_records: string[];
	dns_server: string;
};

/** Writable fields of create, PATCH and the draft test (S2-API-6 adds `site_id`). */
export type SiteDraft = HttpDraft | RawDraft | DnsDraft;

/** What a name has now (S22-API-2); `error` is the class of a failed lookup. */
export type DnsRecords = { records: string[]; omitted: number; error: string };

export type HttpDraft = SharedDraft & {
	type: 'http';
	url: string;
	method: SiteMethod;
	body: string;
	headers: Record<string, string>;
	expected_status: string;
	keyword: string;
	keyword_mode: KeywordMode;
	/** In the order they are checked; all must hold (S23-VAL-1). */
	conditions: Condition[];
	follow_redirects: boolean;
	tls_skip_verify: boolean;
	check_ssl: boolean;
	check_domain: boolean;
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
	/** Seconds down inside maintenance windows, not part of `pct` (S20-UP-2). */
	maintenance_s: number;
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
