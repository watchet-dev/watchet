// Stage 1 Block A notification types: docs/spec/impl/stage-1/03-api.md, "Types"; Stage 9
// (docs/spec/impl/stage-9/00-telegram-bot.md) adds the hub's own bot and the channel's language;
// Stage 15 (docs/spec/impl/stage-15/00-channels.md) the webhook, ntfy and email channels; Stage 16
// (docs/spec/impl/stage-16/00-chat.md) the chat and push channels and the incident's Telegram ack.
import type { Lang } from './core.js';

export type ChannelType =
	'telegram' | 'webhook' | 'ntfy' | 'email' | 'slack' | 'discord' | 'googlechat' | 'pushover';

/** The types that post to a chat through an incoming webhook (S16-CH-1). */
export type ChatType = 'slack' | 'discord' | 'googlechat';

/**
 * Telegram config as the hub returns it. Own bot: `bot_token` masked. Hub bot (S9-CH-2): `hub_bot`
 * and the chat's title, no token. `chat_id` is masked for observers.
 */
export type TelegramConfig = {
	bot_token?: string;
	chat_id: string | number;
	hub_bot?: boolean;
	chat_title?: string;
};

/**
 * Webhook config (S15-WH-1, S15-CH-2): header values masked; the secret in full only in the answer
 * that created or replaced it, masked afterwards. `url` is masked for observers.
 */
export type WebhookConfig = {
	url: string;
	method: 'POST' | 'PUT';
	headers: Record<string, string>;
	secret: string;
};

/** ntfy config (S15-NTFY-1): `token` masked when set, `topic` masked for observers. */
export type NtfyConfig = { url: string; topic: string; token?: string };

/** Email config (S15-MAIL-1): the recipients, each masked for observers. */
export type EmailConfig = { to: string[] };

/**
 * Slack, Discord or Google Chat config (S16-CH-2): the whole webhook URL is a secret, so only its
 * host comes back, masked for observers.
 */
export type ChatConfig = { host: string };

/** Pushover config (S16-PO-1, S16-CH-2): the token and the user key masked. */
export type PushoverConfig = {
	token: string;
	user: string;
	emergency: boolean;
	retry_s: number;
	expire_s: number;
};

/**
 * The type and its config, told apart by `type`. A config the hub cannot read (a lost key, a damaged
 * row) comes back empty, so the newer types' fields may be missing.
 */
export type ChannelKind =
	| { type: 'telegram'; config: TelegramConfig }
	| { type: 'webhook'; config: Partial<WebhookConfig> }
	| { type: 'ntfy'; config: Partial<NtfyConfig> }
	| { type: 'email'; config: Partial<EmailConfig> }
	| { type: ChatType; config: Partial<ChatConfig> }
	| { type: 'pushover'; config: Partial<PushoverConfig> };

export type Channel = ChannelKind & {
	id: string;
	name: string;
	enabled: boolean;
	is_default: boolean;
	/** Language and time zone of the messages (S9-CH-1). */
	lang: Lang;
	tz: string;
	/** '' before the first send, then 'ok' or 'failed'. */
	last_status: string;
	last_error: string;
	last_sent_ms: number | null;
	/** Id of the user who added it, null when the hub no longer knows (S0-MEM-6). */
	created_by: string | null;
	created: number;
	updated: number;
};

export type ChannelTest = { ok: boolean; error?: string };

/** GET /smtp: whether the hub can send email (S15-SMTP-3). */
export type SMTPState = { configured: boolean };

/** GET /telegram-bot: the hub's own bot, '' without one (S9-BOT-2). */
export type HubBotName = { username: string };

/** POST and GET …/telegram-links (S9-LNK-1, S9-LNK-2); `url` only in the POST answer. */
export type TelegramLink = {
	id: string;
	url?: string;
	bot: string;
	group: boolean;
	expires_ms: number;
	state: 'waiting' | 'connected' | 'failed' | 'expired';
	error: '' | 'channel_limit' | 'forbidden';
	channel_id: string | null;
};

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
	/** Who acknowledged it from a Telegram alert (S16-TG-7); '' after an ack in the web UI. */
	acked_by: string;
};

export type DeliveryEvent =
	'opened' | 'escalated' | 'reminder' | 'resolved' | 'point' | 'summary' | 'report' | 'test';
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
export type HeartbeatRef = { id: string; name: string };
export type SSLTargetRef = { id: string; host: string; port: number };
export type ServerRef = { id: string; name: string };
export type ErrorProjectRef = { id: string; name: string };
export type BackupJobRef = { id: string; server_name: string; source: { name: string } };
export type BackupRepoRef = { id: string; server_name: string };
