// Workspace dashboard summary: docs/spec/impl/stage-1/03-api.md (`Summary`) plus the keys stages 2–10
// register (`sites`, `heartbeats`, `ssl`, `servers`, `errors`, `backups`). A key is null when its module failed or was
// slow, and absent when the module is not built in; the page hides its card in both cases.
import type { RunStatus } from './backups.js';
import type { HeartbeatsTile } from './heartbeats.js';
import type { Delivery, Severity } from './notifications.js';

export type Problem = {
	incident_id: string;
	source_type: string;
	source_id: string;
	name: string;
	kind: string;
	severity: Severity;
	started_ms: number;
	reason: string;
	/** SPA path of the affected object, e.g. "/w/acme/sites/01H…". */
	url: string;
};

/** A mandatory notice of the last 30 days that no channel has delivered. */
export type Notice = { incident_id: string; kind: string; at: number; reason: string };

export type SiteStatus = 'up' | 'down' | 'degraded' | 'unknown' | 'paused';

export type SitesTile = {
	total: number;
	up: number;
	down: number;
	degraded: number;
	unknown: number;
	paused: number;
	/** First 100 sites, worst status first. */
	rows: {
		id: string;
		name: string;
		status: SiteStatus;
		uptime_24h: number | null;
		avg_ms_24h: number | null;
	}[];
};

/** Counts of enabled certificate targets by state. */
export type SSLTile = {
	total: number;
	pending: number;
	ok: number;
	expiring: number;
	expired: number;
	invalid: number;
	error: number;
};

export type ServerStatus = 'online' | 'offline' | 'pending';

export type ServersTile = {
	total: number;
	online: number;
	offline: number;
	pending: number;
	/** First 100 servers, offline first. */
	cards: {
		id: string;
		name: string;
		status: ServerStatus;
		cpu: number | null;
		mem_pct: number | null;
		disk_max_pct: number | null;
	}[];
};

export type ErrorsTile = {
	unresolved: number;
	new_24h: number;
	/** At most 5 unresolved issues, most recently seen first. */
	latest: {
		issue_id: string;
		project_id: string;
		project: string;
		title: string;
		last_seen_ms: number;
	}[];
};

export type BackupsTile = {
	jobs: number;
	ok: number;
	failed: number;
	missed: number;
	running: number;
	/** At most 5 runs, newest first; `at_ms` is the finish, else start, else queue time. */
	latest: {
		run_id: string;
		job_id: string;
		name: string;
		server: string;
		status: RunStatus;
		at_ms: number;
	}[];
};

export type Summary = {
	problems: Problem[];
	recent: Delivery[];
	notices: Notice[];
	workspace: { allow_private_targets: boolean; limits: Record<string, number> };
	/** What the workspace holds of each quota, keyed like `workspace.limits`; `backup_gb` in bytes. */
	usage: Record<string, number>;
	sites?: SitesTile | null;
	heartbeats?: HeartbeatsTile | null;
	ssl?: SSLTile | null;
	servers?: ServersTile | null;
	errors?: ErrorsTile | null;
	backups?: BackupsTile | null;
};
