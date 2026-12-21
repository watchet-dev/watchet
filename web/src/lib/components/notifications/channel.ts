// Channel form logic: draft ↔ request bodies (S1-API-2, S1-API-3, S9-CH-1, S15-CH-1) and field errors.
import { ApiError } from '#lib/api/http.js';
import type { Lang } from '#lib/api/types/core.js';
import type { Channel, ChannelType, TelegramLink } from '#lib/api/types/notifications.js';
import { has, t } from '#lib/i18n/index.svelte.js';
import { headerRow, MASK, type HeaderRow } from '#lib/components/sites/form.js';
import { errorMessage, fieldMessage } from '#lib/utils/errors.js';

/** What the first step of Add channel offers: Telegram comes as two choices (S9-UI-1). */
export type ChannelChoice = 'hub_bot' | 'own' | 'webhook' | 'ntfy' | 'email';

export type ChannelDraft = {
	type: ChannelType;
	name: string;
	enabled: boolean;
	is_default: boolean;
	lang: Lang;
	tz: string;
	/** Telegram with an own bot. */
	bot_token: string;
	chat_id: string;
	/** The webhook's URL, or the ntfy server. */
	url: string;
	method: 'POST' | 'PUT';
	headers: HeaderRow[];
	/** ntfy. */
	topic: string;
	token: string;
	/** Remove the stored ntfy token. */
	clear_token: boolean;
	/** Email recipients as typed: separated by commas, spaces or new lines. */
	to: string;
};

/** The ntfy server a new channel starts with (S15-NTFY-1). */
export const NTFY_SERVER = 'https://ntfy.sh';

/** At most this many webhook headers (S15-WH-1). */
export const MAX_HEADERS = 10;

/** A new channel speaks the language of the account that adds it. */
export const emptyDraft = (lang: Lang, tz: string): ChannelDraft => ({
	type: 'telegram',
	name: '',
	enabled: true,
	is_default: true,
	lang,
	tz,
	bot_token: '',
	chat_id: '',
	url: '',
	method: 'POST',
	headers: [],
	topic: '',
	token: '',
	clear_token: false,
	to: ''
});

/** The draft for the type picked in the first step; an ntfy channel starts on the public server. */
export function withType(d: ChannelDraft, choice: Exclude<ChannelChoice, 'hub_bot'>): ChannelDraft {
	const type = choice === 'own' ? 'telegram' : choice;
	return { ...d, type, url: type === 'ntfy' ? NTFY_SERVER : '' };
}

export function draftOf(c: Channel): ChannelDraft {
	const d: ChannelDraft = {
		...emptyDraft(c.lang, c.tz),
		type: c.type,
		name: c.name,
		enabled: c.enabled,
		is_default: c.is_default
	};
	switch (c.type) {
		case 'telegram':
			return { ...d, chat_id: String(c.config.chat_id ?? '') };
		case 'webhook':
			return {
				...d,
				url: c.config.url ?? '',
				method: c.config.method ?? 'POST',
				headers: Object.entries(c.config.headers ?? {}).map(([k, v]) => headerRow(k, v))
			};
		case 'ntfy':
			return { ...d, url: c.config.url ?? '', topic: c.config.topic ?? '' };
		case 'email':
			return { ...d, to: (c.config.to ?? []).join('\n') };
	}
}

/** A chat connected through the hub's own bot (S9-CH-2): its config is the hub's, not the form's. */
export const isHubBot = (c: Channel | null | undefined) =>
	c?.type === 'telegram' && !!c.config.hub_bot;

/** A numeric Telegram chat id (groups are negative); anything else is sent as an "@channel" string. */
const NUMERIC_CHAT_ID = /^-?\d+$/;

/** Separators between typed email addresses: commas, semicolons and any white space. */
const ADDRESS_SEPARATORS = /[\s,;]+/;

/** The scheme of an http or https URL, left out where the list shows a server. */
const HTTP_SCHEME = /^https?:\/\//;

/** The prefix of a config field in a validation error (S15-CH-1). */
const CONFIG_KEY = /^config\./;

/** The hub takes a numeric chat id as a JSON number and a public handle as a string. */
export const chatValue = (s: string): number | string =>
	NUMERIC_CHAT_ID.test(s.trim()) ? Number(s.trim()) : s.trim();

/** The typed recipients, in order, without empty entries. */
export const addresses = (s: string): string[] => s.split(ADDRESS_SEPARATORS).filter(Boolean);

/** Header rows as the hub takes them; a masked value is sent back so the hub keeps the stored one. */
export function headersOf(rows: HeaderRow[]): Record<string, string> {
	const out: Record<string, string> = {};
	for (const r of rows) if (r.name.trim()) out[r.name.trim()] = r.value;
	return out;
}

function configOf(d: ChannelDraft): Record<string, unknown> {
	switch (d.type) {
		case 'telegram':
			return { bot_token: d.bot_token.trim(), chat_id: chatValue(d.chat_id) };
		case 'webhook':
			return { url: d.url.trim(), method: d.method, headers: headersOf(d.headers) };
		case 'ntfy':
			return {
				url: d.url.trim(),
				topic: d.topic.trim(),
				...(d.token.trim() ? { token: d.token.trim() } : {})
			};
		case 'email':
			return { to: addresses(d.to) };
	}
}

export const createBody = (d: ChannelDraft) => ({
	name: d.name.trim(),
	type: d.type,
	enabled: d.enabled,
	is_default: d.is_default,
	lang: d.lang,
	tz: d.tz.trim(),
	config: configOf(d)
});

/** The link that connects a chat to the hub's bot takes the channel's settings (S9-LNK-1). */
export const linkBody = (d: ChannelDraft, group: boolean) => ({
	name: d.name.trim(),
	lang: d.lang,
	tz: d.tz.trim(),
	enabled: d.enabled,
	is_default: d.is_default,
	group
});

/** The hub's link opens Telegram only: any other scheme or host is not put into a link. */
export const telegramURL = (url: string | undefined): string | undefined =>
	url?.startsWith('https://t.me/') ? url : undefined;

/** What the form says about a link that is not connected yet (S9-LNK-2). */
export function linkNotice(l: TelegramLink): string {
	if (l.state === 'connected') return 'notifications.link.connected';
	if (l.state === 'expired') return 'notifications.link.expired';
	if (l.state === 'failed') return `notifications.link.failed_${l.error || 'forbidden'}`;
	return l.group ? 'notifications.link.waiting_group' : 'notifications.link.waiting_private';
}

const sameJSON = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** The config keys that changed; secrets (a token, a header value) only when a new one was typed. */
function configChanges(c: Channel, d: ChannelDraft): Record<string, unknown> {
	const out: Record<string, unknown> = {};
	switch (c.type) {
		case 'telegram':
			if (d.bot_token.trim()) out.bot_token = d.bot_token.trim();
			if (d.chat_id.trim() !== String(c.config.chat_id ?? '')) out.chat_id = chatValue(d.chat_id);
			break;
		case 'webhook': {
			if (d.url.trim() !== (c.config.url ?? '')) out.url = d.url.trim();
			if (d.method !== (c.config.method ?? 'POST')) out.method = d.method;
			const headers = headersOf(d.headers);
			if (!sameJSON(headers, c.config.headers ?? {})) out.headers = headers;
			break;
		}
		case 'ntfy':
			if (d.url.trim() !== (c.config.url ?? '')) out.url = d.url.trim();
			if (d.topic.trim() !== (c.config.topic ?? '')) out.topic = d.topic.trim();
			if (d.clear_token) out.token = '';
			else if (d.token.trim()) out.token = d.token.trim();
			break;
		case 'email': {
			const to = addresses(d.to);
			if (!sameJSON(to, c.config.to ?? [])) out.to = to;
			break;
		}
	}
	return out;
}

/** Only what changed; a hub bot chat's config is never sent. */
export function patchBody(c: Channel, d: ChannelDraft) {
	const body: Record<string, unknown> = {};
	if (d.name.trim() !== c.name) body.name = d.name.trim();
	if (d.enabled !== c.enabled) body.enabled = d.enabled;
	if (d.is_default !== c.is_default) body.is_default = d.is_default;
	if (d.lang !== c.lang) body.lang = d.lang;
	if (d.tz.trim() !== c.tz) body.tz = d.tz.trim();
	if (isHubBot(c)) return body;
	const config = configChanges(c, d);
	if (Object.keys(config).length) body.config = config;
	return body;
}

/** The webhook secret in full, only in the answer that created or replaced it (S15-WH-2). */
export const freshSecret = (c: Channel): string =>
	c.type === 'webhook' && c.config.secret && !c.config.secret.startsWith(MASK)
		? c.config.secret
		: '';

/** Where a channel sends, for the list (S15-UI-2). */
export function channelTarget(c: Channel): string {
	switch (c.type) {
		case 'telegram':
			return String(c.config.chat_title || (c.config.chat_id ?? ''));
		case 'webhook':
			return c.config.url ?? '';
		case 'ntfy':
			return c.config.url && c.config.topic
				? `${c.config.url.replace(HTTP_SCHEME, '')}/${c.config.topic}`
				: '';
		case 'email':
			return (c.config.to ?? []).join(', ');
	}
}

const CONFIG_FIELDS = ['bot_token', 'chat_id', 'url', 'method', 'headers', 'topic', 'token', 'to'];
type ConfigField =
	'bot_token' | 'chat_id' | 'url' | 'method' | 'headers' | 'topic' | 'token' | 'to';

export type ChannelErrors = Partial<Record<'name' | 'lang' | 'tz' | 'form' | ConfigField, string>>;

const isConfigField = (k: string): k is ConfigField => CONFIG_FIELDS.includes(k);

/** A config field error of a Stage 15 type: its own text, then the common one, then the hub's. */
function configMessage(field: string, code: string, message: string): string {
	const key = `notifications.cfg.${field}.${code}`;
	return has(key) ? t(key) : fieldMessage(code, message);
}

/** Telegram config errors name their key in the message only (S1-TG-1). */
function telegramField(key: string, message: string): ConfigField | 'form' {
	if (key.includes('bot_token') || message.includes('bot_token')) return 'bot_token';
	if (key.includes('chat_id') || message.includes('chat_id')) return 'chat_id';
	return 'form';
}

/** Maps a failed save to the fields it names. */
export function channelErrors(e: unknown, type: ChannelType = 'telegram'): ChannelErrors {
	if (!(e instanceof ApiError) || e.code !== 'validation')
		return { form: errorMessage(e, 'notifications') };
	const out: ChannelErrors = {};
	for (const [key, f] of Object.entries(e.fields)) {
		const field = key.replace(CONFIG_KEY, '');
		if (key === 'name' || key === 'lang' || key === 'tz') out[key] = f.message;
		else if (type === 'telegram') out[telegramField(key, f.message)] = f.message;
		else if (key !== field && isConfigField(field))
			out[field] = configMessage(field, f.code, f.message);
		else out.form = configMessage('config', f.code, f.message);
	}
	if (!Object.keys(out).length) out.form = e.message;
	return out;
}
