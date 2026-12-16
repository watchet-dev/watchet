// Stage 5 backups types: docs/spec/impl/stage-5/03-api.md, "Types". Times are unix ms; null when unset.

export type SourceType = 'postgres' | 'mysql' | 'sqlite';

export type SourceDetails = {
	id: string;
	name: string;
	type: SourceType;
	/** Container name for a Docker source, '' otherwise. */
	docker: string;
	database: string;
	present: boolean;
	error: string;
};

export type Source = SourceDetails & {
	server_id: string;
	server_name: string;
	tool_version: string;
	job_id: string;
	updated: number;
};

export type Retention = { last: number; daily: number; weekly: number; monthly: number };

/** '' until the first run finishes. */
export type JobStatus = '' | 'success' | 'failed' | 'outcome_unknown';

export type Job = {
	id: string;
	server_id: string;
	server_name: string;
	time_zone: string;
	/** The owner's name for the job; null shows the source name. */
	label: string | null;
	source: SourceDetails;
	enabled: boolean;
	schedule: string;
	next_run_ms: number | null;
	retention: Retention;
	retention_pending: Retention | null;
	retention_effective_ms: number | null;
	timeout_s: number;
	last_status: JobStatus;
	last_run_ms: number | null;
	last_success_ms: number | null;
	last_size_bytes: number | null;
	missed_since_ms: number | null;
	snapshot_count: number;
	active_run_id: string | null;
};

export type JobFilter = 'all' | 'enabled' | 'disabled' | 'failed' | 'missed';

export type JobPatch = Partial<
	Pick<Job, 'enabled' | 'schedule' | 'retention' | 'timeout_s'> & { label: string }
>;

export type RunStatus = 'queued' | 'running' | 'success' | 'failed' | 'outcome_unknown';

export type Run = {
	id: string;
	job_id: string;
	trigger: 'schedule' | 'manual';
	slot_ms: number | null;
	status: RunStatus;
	created_ms: number;
	started_ms: number | null;
	finished_ms: number | null;
	duration_ms: number | null;
	snapshot_id: string | null;
	dump_bytes: number | null;
	added_bytes: number | null;
	error: string;
	log_tail: string;
};

export type Snapshot = {
	repo_id: string;
	snapshot_id: string;
	short_id: string;
	source_name: string;
	job_id: string | null;
	file_name: string;
	time_ms: number;
	received_ms: number;
	size_bytes: number;
	present: boolean;
};

export type MaintenanceWindow = {
	open_ms: number;
	close_ms: number | null;
	held: boolean;
	allowed: boolean;
};

export type Repo = {
	id: string;
	server_id: string;
	server_name: string;
	server_live: boolean;
	restic_version: string;
	initialized_ms: number | null;
	password_confirmed_ms: number | null;
	used_bytes: number;
	trash_bytes: number;
	unknown_snapshots: number;
	last_maintenance_ms: number | null;
	last_maintenance_ok: boolean | null;
	/** The failed last maintenance's error and log tail, empty otherwise (S5-MAI-6). */
	last_maintenance_error: string;
	last_maintenance_log: string;
	last_check_ms: number | null;
	last_check_ok: boolean | null;
	maintenance_active: boolean;
	/** A maintenance or check alert of the repository is open (S5-MAI-6). */
	maintenance_alerts_open: boolean;
	window: MaintenanceWindow | null;
	large_cleanup_allowed: boolean;
	archived_ms: number | null;
	archived_reason: string | null;
	repo_url: string | null;
};

export type Storage = {
	used_bytes: number;
	trash_bytes: number;
	limit_bytes: number;
	repos: {
		repo_id: string;
		server_name: string;
		archived: boolean;
		used_bytes: number;
		trash_bytes: number;
	}[];
};

export type ReadToken = {
	username: string;
	token: string;
	expires_ms: number;
	as_of_ms: number | null;
	repo_url: string;
};

export type RunAccepted = { run_id: string };
export type MaintainAccepted = { command_id: string };

/** The fields of Stage 1 `Server` this area reads (servers without sources get the setup guide). */
export type BackupServerRef = { id: string; name: string };
