// Stage 1 Block A notification types: docs/spec/impl/stage-1/03-api.md, "Types".

export type ChannelType = 'telegram';

/** Telegram config as the hub returns it: `bot_token` is masked, `chat_id` too for observers. */
export type TelegramConfig = { bot_token: string; chat_id: string | number };

export type Channel = {
	id: string;
	name: string;
	type: ChannelType;
	enabled: boolean;
	is_default: boolean;
	config: TelegramConfig;
	/** '' before the first send, then 'ok' or 'failed'. */
	last_status: string;
	last_error: string;
	last_sent_ms: number | null;
	created: number;
	updated: number;
};

export type ChannelTest = { ok: boolean; error?: string };

export type Rule = {
	id: string;
	name: string;
	kind: string;
	target_type: string;
	/** '' for the workspace's global rule of a kind. */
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

export type Severity = 'info' | 'warning' | 'critical';

export type Incident = {
	id: string;
	source_type: string;
	source_id: string;
	detail_id: string;
	source_name: string;
	kind: string;
	rule_id: string | null;
	severity: Severity;
	state: 'open' | 'resolved';
	point: boolean;
	cause: string;
	last_reason: string;
	url: string;
	value: number;
	started_ms: number;
	resolved_ms: number | null;
	last_seen_ms: number;
	event_count: number;
	acked: boolean;
};

export type DeliveryEvent =
	'opened' | 'escalated' | 'reminder' | 'resolved' | 'point' | 'summary' | 'test';
export type DeliveryState = 'pending' | 'sent' | 'failed' | 'skipped';

export type Delivery = {
	id: string;
	incident_id: string | null;
	channel_id: string | null;
	event: DeliveryEvent;
	state: DeliveryState;
	ok: boolean;
	error: string;
	attempts: number;
	next_attempt_ms: number | null;
	sent_ms: number | null;
	title: string;
	created: number;
};

// Minimal shapes of other areas' list rows, used to name and pick the target of a per-target rule.
export type SiteRef = { id: string; name: string };
export type SSLTargetRef = { id: string; host: string; port: number };
export type ServerRef = { id: string; name: string };
export type ErrorProjectRef = { id: string; name: string };
export type BackupJobRef = { id: string; server_name: string; source: { name: string } };
export type BackupRepoRef = { id: string; server_name: string };
