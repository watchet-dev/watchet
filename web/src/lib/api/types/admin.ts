// Hub admin area: settings, self-backups, system. Contracts: docs/spec/impl/stage-0/03-api.md
// (routes 13-14, 38-40), 05-operations.md (S0-OBS-3); later stages add settings fields
// (stage-1 and stage-1b 03-api.md, "Settings route 14 gains …").
import type { Target } from './backups.js';
import type { Settings } from './core.js';

export type { AdminUser, Workspace, WorkspaceStatus } from './core.js';

/** GET/PATCH /settings with the fields later stages add; absent on a hub without that stage. */
export type HubSettings = Settings & {
	netcheck_targets?: string;
	retention_notifications_d?: number;
	agent_min_version?: string;
	retention_commands_d?: number;
};

/** Writable subset for PATCH /settings (S0-SET-1). */
export type SettingsPatch = Partial<
	Omit<
		HubSettings,
		| 'public_url_locked'
		| 'machine_url_locked'
		| 'effective_public_url'
		| 'effective_machine_url'
		| 'updated'
	>
>;

/** GET/PATCH /workspaces/{id}/limits (stage-1 03-api.md, S1-API-8). */
export type WorkspaceLimits = {
	workspace_id: string;
	allow_private_targets: boolean;
	allow_hub_storage: boolean;
	limits: Record<string, number>;
};

/** GET /health (health.Snapshot): 200 while everything is OK, 503 with the same body otherwise. */
export type HubHealth = {
	ok: boolean;
	version: string;
	db_ok: boolean;
	components: Record<string, { ok: boolean; detail: string }>;
};

/** GET/PUT /hub/telegram-bot (S9-BOT-1, S9-BOT-3): the hub's own bot; `token` is masked. */
export type HubBot = {
	username: string;
	token: string;
	state: 'off' | 'starting' | 'ok' | 'conflict' | 'unauthorized' | 'unreachable';
	error: string;
	checked_ms: number | null;
};

/**
 * GET/PUT /hub/smtp (S15-SMTP-1): the hub's mail server; `password` is masked when one is stored,
 * '' otherwise. `sent_24h` counts the emails of the last 24 hours against `daily_limit`.
 */
export type SMTPSettings = {
	host: string;
	port: number;
	security: 'starttls' | 'tls';
	user: string;
	password: string;
	from: string;
	daily_limit: number;
	sent_24h: number;
};

/** GET /hub/netcheck (netcheck.Status): the last probe of the hub's connectivity targets. */
export type NetcheckStatus = {
	online: boolean;
	online_for_s: number;
	checked_ms: number;
	targets: { target: string; ok: boolean; error: string }[];
};

/** GET /hub/backups/storage (backups.HubUsage): restic storage of every workspace and the disk. */
export type HubBackupStorage = {
	used_bytes: number;
	trash_bytes: number;
	free_bytes: number;
	total_bytes: number;
	reserve_bytes: number;
	/** null while dumps are on the hub disk (S14-API-6). */
	hub_bucket: HubBucket | null;
	/** null when nothing is left to move. */
	move: HubMove | null;
};

export type HubBucket = {
	endpoint: string;
	bucket: string;
	prefix: string;
	region: string;
	ok: boolean;
	error: string;
	versioning: string;
	/** '' (none), 'GOVERNANCE' or 'COMPLIANCE'. */
	lock_mode: string;
	lock_days: number;
};

export type HubMove = {
	repos_left: number;
	current: {
		repo_id: string;
		workspace_slug: string;
		server_name: string;
		phase: 'copying' | 'verifying';
		files_done: number;
		files_total: number;
		bytes_done: number;
		bytes_total: number;
	} | null;
	error: string;
	error_ms: number | null;
};

/** GET /hub/backups/targets item: a pending target change with its workspace (S14-API-5). */
export type PendingTarget = Target & { workspace_slug: string; workspace_name: string };

/** GET /self-backups item, POST /self-backups answer. */
export type SelfBackup = { name: string; size: number; created: number };

/** jobs.Status as the hub encodes it (no JSON tags: Go field names, RFC 3339 times). */
export type JobStatus = {
	Name: string;
	Schedule: string;
	LastErr: string;
	Running: boolean;
	NextRun: string;
	LastStart: string;
	LastFinish: string;
	LastSuccess: string;
	Runs: number;
	Failures: number;
	Skipped: number;
};

/** GET /system (S0-OBS-3). */
export type SystemInfo = {
	version: string;
	commit: string;
	build_date: string;
	go_version: string;
	sqlite_version: string;
	started_ms: number;
	uptime_s: number;
	rss_bytes: number;
	goroutines: number;
	data_dir: string;
	data_dir_bytes: number;
	db_bytes: number;
	wal_bytes: number;
	disk_free_bytes: number;
	disk_low: boolean;
	config: { key: string; value: string; source: string }[];
	url_locks: { public_url: boolean; machine_url: boolean };
	keyring: { active_kid: string; kids: string[] };
	jobs: JobStatus[];
	writer: {
		queue_normal: number;
		queue_low: number;
		commits: number;
		rollbacks: number;
		busy: number;
		slow: number;
	};
};
