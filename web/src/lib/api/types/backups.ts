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
export type JobStatus = '' | 'never' | 'success' | 'failed' | 'outcome_unknown';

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
	/** Alert when a dump is less than half the recent median (S14-SHR-1). */
	shrink_alert: boolean;
};

export type JobFilter = 'all' | 'enabled' | 'disabled' | 'failed' | 'missed';

export type JobPatch = Partial<
	Pick<Job, 'enabled' | 'schedule' | 'retention' | 'timeout_s' | 'shrink_alert'> & { label: string }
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
	/** Where the repository lives (S14-API-1). */
	target: TargetKind;
	target_id: string | null;
	storage: 'disk' | 'bucket' | 'sftp';
	/** The directory on the hub disk, or the bucket and prefix. */
	location: string;
	/** Archived because the workspace's target changed. */
	frozen: boolean;
	moving: boolean;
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

export type TargetKind = 'hub' | 'bucket' | 'sftp';
/** How the hub signs in to an SFTP server (S19-TGT-1). */
export type ServerAuth = 'key' | 'password';
export type TargetState = 'proposed' | 'approved';

/** A workspace's storage target (S14-API-2). The secret key is never returned. */
export type Target = {
	id: string;
	kind: TargetKind;
	/** The workspace's name for an own bucket; empty for hub storage. */
	name: string;
	endpoint: string;
	region: string;
	bucket: string;
	prefix: string;
	path_style: boolean;
	access_key_id: string;
	versioning: string;
	state: string;
	proposed_by: string;
	proposed_by_id: string;
	proposed_ms: number;
	approved_by: string | null;
	approved_ms: number | null;
	effective_ms: number | null;
	applied_ms: number | null;
	/** Class of the last failed apply (S14-TGT-12); empty without one and for members without backups.manage. */
	apply_error: string;
	apply_error_ms: number | null;
	/** The settings of an SFTP server (S19-API-1); blank for another kind and for members without backups.manage. */
	host: string;
	port: number;
	username: string;
	path: string;
	auth: ServerAuth | '';
	host_key: string;
	host_fingerprint: string;
	public_key: string;
	/** Null when the server does not tell its free space. */
	free_bytes: number | null;
	total_bytes: number | null;
	space_ms: number | null;
	/** Class of the last failed request to the current server, empty once one works (S19-TGT-9). */
	error: string;
	error_ms: number | null;
};

/** GET /backups/target: `current` is null on hub storage, `pending` null when nothing waits. */
export type TargetStatus = {
	current: Target | null;
	pending: Target | null;
	/** The workspace may keep dumps in hub storage (a hub admin's switch). */
	hub_storage: boolean;
	/** Servers whose repository started empty and that need `backup setup` again (S14-TGT-13). */
	setup_servers: string[];
};

/** The body of POST /backups/target; for the hub only `kind` is sent (S14-API-3). */
export type TargetProposal =
	| { kind: 'hub' }
	| {
			kind: 'bucket';
			name: string;
			endpoint: string;
			region: string;
			bucket: string;
			prefix: string;
			path_style: boolean;
			access_key_id: string;
			secret_access_key: string;
	  }
	| ({
			kind: 'sftp';
			name: string;
			host: string;
			port: number;
			username: string;
			path: string;
	  } & Required<TargetLogin>);

/** The body of POST /backups/target/key (S14-API-8). */
export type TargetKey = { access_key_id: string; secret_access_key: string };

/** The body of POST /backups/target/login (S19-API-4): what is left out stays as it is. */
export type TargetLogin = { auth?: ServerAuth; password?: string; host_key?: string };

/** An SFTP server's host key, read before anything is sent to the server (S19-API-2). */
export type ServerKey = { host_key: string; type: string; fingerprint: string };

/** The step a failed probe stopped at (S14-TGT-2, S19-TGT-4). */
export type ProbeStep =
	| 'put'
	| 'read'
	| 'list'
	| 'delete'
	| 'versioning'
	| 'versions'
	| 'connect'
	| 'host_key'
	| 'login'
	| 'sftp'
	| 'folder';
