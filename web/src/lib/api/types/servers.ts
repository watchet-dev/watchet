// Servers area types. Contracts: docs/spec/impl/stage-1b/03-api.md ("Types": Server, Enrollment),
// docs/spec/impl/stage-3/03-api.md ("Types": Live, Sparklines, Latest, Series, DiskSeries) and the
// Stage 1 Block A rule and incident types used by the server page (docs/spec/impl/stage-1/03-api.md).
// Times are unix ms; IDs are ULID strings.

export type ServerStatus = 'pending' | 'online' | 'offline';

export type HostInfo = {
	hostname: string;
	os: string;
	platform: string;
	kernel: string;
	arch: string;
	cpu_model: string;
	cores: number;
	mem_total: number;
	tz: string;
};

export type Server = {
	id: string;
	name: string;
	tags: string[];
	muted_until_ms: number | null;
	group_id: string | null;
	connected: boolean;
	connected_ms: number | null;
	last_seen_ms: number | null;
	agent_version: string;
	release_version?: string;
	outdated: boolean;
	update_available: boolean;
	update_cmd: string;
	host_info: HostInfo | null;
	capabilities: string[];
	token_prefix: string;
	/** Two running agents use this server's token (S1-GW-15). */
	token_shared: boolean;
	enrolled: boolean;
	enroll_pending: boolean;
	enroll_expires_ms: number | null;
	created: number;
	updated: number;
	// Stage 3 field set (S3-CFG-1, S3-CFG-3).
	status: ServerStatus;
	status_since_ms: number | null;
	last_sample_ms: number | null;
	docker_enabled: boolean;
	docker_alert_removed: boolean;
	docker_history: boolean;
	sample_interval_s: number;
	send_interval_s: number;
	disk_interval_s: number;
	mounts_exclude: string[];
	nic_exclude: string[];
	offline_after_s: number;
};

/** Writable through PATCH servers/:id (R-11, S3-CFG-1). */
export type ServerPatch = Partial<
	Pick<
		Server,
		| 'name'
		| 'tags'
		| 'muted_until_ms'
		| 'group_id'
		| 'docker_enabled'
		| 'docker_alert_removed'
		| 'docker_history'
		| 'sample_interval_s'
		| 'send_interval_s'
		| 'disk_interval_s'
		| 'mounts_exclude'
		| 'nic_exclude'
	>
>;

export type Enrollment = {
	server?: Server;
	enroll_code: string;
	install_cmd: string;
	enroll_expires_ms: number;
};

export type LiveItem = {
	status: ServerStatus;
	status_since_ms: number | null;
	last_sample_ms: number | null;
	offline_after_s: number;
	received_ms: number | null;
	/** Seconds the server's clock is ahead (negative: behind) while the hub discards its samples for it. */
	clock_skew_s: number | null;
	cpu: number | null;
	mem_pct: number | null;
	disk_max_pct: number | null;
	load1: number | null;
	cores: number | null;
	uptime_s: number | null;
	cpu_temp: number | null;
	disk_temp_max: number | null;
	containers: { running: number; down: number } | null;
};

export type Live = { servers: Record<string, LiveItem> };

export type Sparklines = Record<string, { ts_ms: number[]; cpu: (number | null)[] }>;

export type LatestSample = {
	ts_ms: number;
	cpu: number;
	load: [number, number, number];
	mem: { used: number; total: number; cached: number; pct: number };
	swap: { used: number; total: number; pct: number };
	net: { rx: number; tx: number };
	diskio: { read: number; write: number };
	uptime_s: number;
};

export type LatestDisk = {
	mount: string;
	used: number;
	total: number;
	avail: number;
	pct: number;
	inodes_pct: number | null;
};

export type TempKind = 'cpu' | 'disk' | 'other';

/** A temperature sensor in °C; `c` is null when the agent got no usable reading. */
export type LatestTemp = { name: string; kind: TempKind; c: number | null };

/** A fan in revolutions per minute: 0 stands still, null could not be read. */
export type LatestFan = { name: string; rpm: number | null };

export type DockerState = { state: 'ok' | 'unavailable'; error: string; truncated: boolean };

export type Container = {
	name: string;
	image: string;
	state: string;
	seen_running: boolean;
	down_since_ms: number | null;
	cpu: number | null;
	mem_used: number | null;
	mem_limit: number | null;
};

export type Latest = {
	status: ServerStatus;
	status_since_ms: number | null;
	last_sample_ms: number | null;
	offline_after_s: number;
	received_ms: number | null;
	/** Seconds the server's clock is ahead (negative: behind) while the hub discards its samples for it. */
	clock_skew_s: number | null;
	sample: LatestSample | null;
	disks: LatestDisk[];
	/** The newest disk list misses a mount that did not answer or could not be read. */
	disks_partial: boolean;
	temps: LatestTemp[];
	fans: LatestFan[];
	docker: DockerState | null;
	containers: Container[];
};

export type MetricField =
	| 'cpu'
	| 'cpu_max'
	| 'load1'
	| 'load5'
	| 'load15'
	| 'mem_used'
	| 'mem_used_max'
	| 'mem_total'
	| 'mem_cached'
	| 'swap_used'
	| 'swap_total'
	| 'net_rx'
	| 'net_tx'
	| 'disk_read'
	| 'disk_write'
	| 'uptime_s';

export type Resolution = 'raw' | '1m' | '1h' | 'auto';

export type Series = {
	res: Exclude<Resolution, 'auto'>;
	step_s: number;
	ts_ms: number[];
	series: Partial<Record<MetricField, (number | null)[]>>;
};

export type DiskSeries = {
	res: '1m' | '1h';
	step_s: number;
	ts_ms: number[];
	mounts: Record<
		string,
		{
			used: (number | null)[];
			total: (number | null)[];
			pct: (number | null)[];
			pct_max: (number | null)[];
		}
	>;
};

export type TempSeries = {
	res: '1m' | '1h';
	step_s: number;
	ts_ms: number[];
	sensors: Record<string, { kind: TempKind; avg: (number | null)[]; max: (number | null)[] }>;
};

/** Fan speeds in revolutions per minute. */
export type FanSeries = {
	res: '1m' | '1h';
	step_s: number;
	ts_ms: number[];
	fans: Record<string, { avg: (number | null)[]; max: (number | null)[] }>;
};

/** History of one container: CPU in percent of the whole host, memory in bytes (S25-CH-4). */
export type ContainerSeries = {
	res: '1m' | '1h';
	step_s: number;
	ts_ms: number[];
	cpu: (number | null)[];
	cpu_max: (number | null)[];
	mem: (number | null)[];
	mem_max: (number | null)[];
};

/** Alert kinds registered for source type `server`. */
export type ServerAlertKind =
	| 'server_offline'
	| 'cpu'
	| 'mem'
	| 'swap'
	| 'disk'
	| 'load'
	| 'cpu_temp'
	| 'disk_temp'
	| 'container_down';

export type AlertRule = {
	id: string;
	name: string;
	kind: string;
	target_type: string;
	target_id: string;
	threshold: number;
	duration_s: number;
	repeat_s: number;
	enabled: boolean;
	global: boolean;
	mandatory: boolean;
	channel_ids: string[];
	created: number;
	updated: number;
};

/** A command sent to an agent (servers.Command, docs/dev/agent-link.md). `args` and `result` are the agent's JSON. */
export type Command = {
	id: string;
	name: string;
	args: unknown;
	state: 'pending' | 'sent' | 'acked' | 'done' | 'failed' | 'outcome_unknown';
	timeout_s: number;
	redeliver: boolean;
	until_ms: number | null;
	result: unknown;
	error: string;
	created: number;
	sent_ms: number | null;
	acked_ms: number | null;
	last_progress_ms: number | null;
	finished_ms: number | null;
};

export type Incident = {
	id: string;
	source_type: string;
	source_id: string;
	detail_id: string;
	source_name: string;
	kind: string;
	rule_id: string | null;
	severity: 'critical' | 'warning' | 'info';
	state: 'open' | 'resolved';
	point: string;
	cause: string;
	last_reason: string;
	url: string;
	value: number | null;
	started_ms: number;
	resolved_ms: number | null;
	last_seen_ms: number;
	event_count: number;
	acked: boolean;
};
