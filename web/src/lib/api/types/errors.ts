// Stage 4 error tracking types: docs/spec/impl/stage-4/03-api.md, "Types". Times are unix ms.

export type Platform = 'laravel' | 'php' | 'javascript' | 'node' | 'python' | 'go' | 'other';
export type Level = 'fatal' | 'error' | 'warning' | 'info' | 'debug';
export type IssueStatus = 'unresolved' | 'resolved' | 'ignored';
export type IpMode = 'truncate' | 'full' | 'none';

export const PLATFORMS: Platform[] = [
	'laravel',
	'php',
	'javascript',
	'node',
	'python',
	'go',
	'other'
];
export const LEVELS: Level[] = ['fatal', 'error', 'warning', 'info', 'debug'];

export type Project = {
	id: string;
	int_id: number;
	name: string;
	platform: Platform;
	/** null while the machine URL is not set or not usable in a DSN (S4-API-2). */
	dsn: string | null;
	public_key: string;
	allowed_origins: string[];
	rate_limit_per_min: number;
	retention_d: number;
	storage_budget_mb: number;
	max_issues: number;
	paused: boolean;
	muted_until_ms: number | null;
	scrub_enabled: boolean;
	ip_mode: IpMode;
	keep_email: boolean;
	keep_extra: boolean;
	alert_include_message: boolean;
	min_alert_level: Level;
	alert_envs: string[];
	stored_bytes: number;
	dropped: { rate: number; size: number; invalid: number; flood: number; budget: number };
	/** Receipt time of the last event, kept after the event is deleted; null before the first (S4-API-15). */
	last_event_ms: number | null;
	created: number;
	updated: number;
};

export type ProjectDetail = Project & {
	usage: {
		events: number;
		issues: number;
		unresolved: number;
		/** The events of all the hub's projects together reached its limit (S4-STO-2). */
		hub_full: boolean;
	};
};

/** Writable project fields (create and PATCH, "Validation"). */
export type ProjectInput = Partial<
	Pick<
		Project,
		| 'name'
		| 'platform'
		| 'allowed_origins'
		| 'rate_limit_per_min'
		| 'retention_d'
		| 'storage_budget_mb'
		| 'max_issues'
		| 'paused'
		| 'muted_until_ms'
		| 'scrub_enabled'
		| 'ip_mode'
		| 'keep_email'
		| 'keep_extra'
		| 'alert_include_message'
		| 'min_alert_level'
		| 'alert_envs'
	>
>;

export type Issue = {
	id: string;
	project_id: string;
	title: string;
	culprit: string;
	level: Level;
	platform: string;
	status: IssueStatus;
	first_seen_ms: number;
	last_seen_ms: number;
	event_count: number;
	user_count: number;
	environments: string[];
	first_release: string;
	last_release: string;
	last_env: string;
	last_received_ms: number;
	resolved_ms: number | null;
	resolved_in_release: string | null;
	ignored_until_ms: number | null;
	ignore_until_count: number | null;
	regressed_ms: number | null;
	regression_count: number;
};

/** Issue PATCH body (S4-VAL-4). */
export type IssuePatch = {
	status: IssueStatus;
	in_next_release?: boolean;
	ignore_for_s?: number;
	ignore_count?: number;
};

/** Bulk body action (S4-VAL-5). */
export type BulkAction = 'resolve' | 'ignore' | 'unresolve' | 'delete';

export type EventItem = {
	id: string;
	ts_ms: number;
	received_ms: number;
	level: Level;
	release?: string;
	environment: string;
	message?: string;
};

export type Frame = {
	filename?: string;
	abs_path?: string;
	module?: string;
	function?: string;
	lineno?: number;
	colno?: number;
	in_app: boolean;
	pre_context?: string[];
	context_line?: string;
	post_context?: string[];
};

export type ExceptionValue = {
	type?: string;
	value?: string;
	module?: string;
	mechanism?: { type?: string; handled?: boolean };
	frames?: Frame[];
};

export type Breadcrumb = {
	/** Unix seconds, as the SDKs send it. */
	timestamp?: number;
	type?: string;
	category?: string;
	level?: string;
	message?: string;
	data?: Record<string, unknown>;
};

export type NameVersion = { name?: string; version?: string };

export type EventDetail = {
	id: string;
	issue_id: string;
	ts_ms: number;
	received_ms: number;
	level: Level;
	platform: string;
	logger?: string;
	transaction?: string;
	release?: string;
	environment: string;
	server_name?: string;
	dist?: string;
	message?: string;
	title: string;
	culprit?: string;
	exceptions?: ExceptionValue[];
	user?: { id?: string; username?: string; email?: string; ip_address?: string };
	request?: { url?: string; method?: string; headers?: Record<string, string> };
	tags?: [string, string][];
	contexts?: {
		os?: NameVersion;
		runtime?: NameVersion;
		browser?: NameVersion;
		device?: { family?: string; model?: string };
		app?: NameVersion;
		trace_id?: string;
	};
	breadcrumbs?: Breadcrumb[];
	fingerprint?: string[];
	sdk?: NameVersion;
	extra?: Record<string, unknown>;
};

export type Histogram = { step_s: number; ts_ms: number[]; n: number[] };

/** A release the errors of a project, or of the workspace's projects, came from (S24-REL-4). */
export type Release = { release: string; first_seen_ms: number; last_seen_ms: number };
