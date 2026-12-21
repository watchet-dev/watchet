// Heartbeat monitors: docs/spec/impl/stage-10/00-heartbeats.md, "Workspace API".

export type HeartbeatStatus = 'new' | 'up' | 'down' | 'paused';
export type ScheduleKind = 'period' | 'cron';
export type PingKind = 'success' | 'start' | 'fail';
export type UptimeWindow = '24h' | '7d' | '30d';

export type Heartbeat = {
	id: string;
	name: string;
	schedule_kind: ScheduleKind;
	/** Seconds between runs; 0 for a cron schedule. */
	period_s: number;
	/** Five-field cron; '' for a period schedule. */
	cron: string;
	/** IANA zone of the cron; '' for a period schedule. */
	time_zone: string;
	grace_s: number;
	status: HeartbeatStatus;
	status_since_ms: number;
	paused: boolean;
	muted_until_ms: number | null;
	group_id: string | null;
	/** Only for members who hold heartbeats.manage (S10-HB-4). */
	ping_url: string | null;
	last_ping_ms: number | null;
	last_ping_kind: PingKind | null;
	last_duration_ms: number | null;
	run_started_ms: number | null;
	/** When the next run is expected, without the grace. */
	next_due_ms: number | null;
	/** When a missing ping turns the heartbeat down. */
	deadline_ms: number | null;
	/** Percent of time up per window, null when nothing counted; the list carries only '30d'. */
	uptime: Partial<Record<UptimeWindow, number | null>>;
	created: number;
	updated: number;
};

/** Writable fields (S10-API-2): a period schedule sends period_s, a cron one sends cron and time_zone. */
export type HeartbeatDraft = {
	name: string;
	schedule_kind: ScheduleKind;
	grace_s: number;
	group_id: string | null;
	period_s?: number;
	cron?: string;
	time_zone?: string;
};

export type HeartbeatPing = {
	id: number;
	ts_ms: number;
	kind: PingKind;
	/** Run id the job sent with `?rid=`, '' without one. */
	rid: string;
	ip: string;
	duration_ms: number | null;
	/** First 500 bytes of the request body, control characters removed. */
	body: string;
};

/** The dashboard summary's `heartbeats` key (S10-API-4). */
export type HeartbeatsTile = {
	total: number;
	up: number;
	down: number;
	new: number;
	paused: number;
};
