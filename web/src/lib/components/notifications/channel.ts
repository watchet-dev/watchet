// Channel form logic: draft ↔ request bodies (S1-API-2, S1-API-3, S9-CH-1) and field errors.
import { ApiError } from '#lib/api/http.js';
import type { Lang } from '#lib/api/types/core.js';
import type { Channel, TelegramLink } from '#lib/api/types/notifications.js';
import { errorMessage } from '#lib/utils/errors.js';

export type ChannelDraft = {
	name: string;
	bot_token: string;
	chat_id: string;
	enabled: boolean;
	is_default: boolean;
	lang: Lang;
	tz: string;
};

/** A new channel speaks the language of the account that adds it. */
export const emptyDraft = (lang: Lang, tz: string): ChannelDraft => ({
	name: '',
	bot_token: '',
	chat_id: '',
	enabled: true,
	is_default: true,
	lang,
	tz
});

export const draftOf = (c: Channel): ChannelDraft => ({
	name: c.name,
	bot_token: '',
	chat_id: String(c.config.chat_id ?? ''),
	enabled: c.enabled,
	is_default: c.is_default,
	lang: c.lang,
	tz: c.tz
});

/** A chat connected through the hub's own bot (S9-CH-2): its config is the hub's, not the form's. */
export const isHubBot = (c: Channel | null | undefined) => !!c?.config.hub_bot;

/** A numeric Telegram chat id (groups are negative); anything else is sent as an "@channel" string. */
const NUMERIC_CHAT_ID = /^-?\d+$/;

/** The hub takes a numeric chat id as a JSON number and a public handle as a string. */
export const chatValue = (s: string): number | string =>
	NUMERIC_CHAT_ID.test(s.trim()) ? Number(s.trim()) : s.trim();

export const createBody = (d: ChannelDraft) => ({
	name: d.name.trim(),
	type: 'telegram',
	enabled: d.enabled,
	is_default: d.is_default,
	lang: d.lang,
	tz: d.tz.trim(),
	config: { bot_token: d.bot_token.trim(), chat_id: chatValue(d.chat_id) }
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

/** Only what changed; the token is sent only when a new one was typed, so the stored one stays. */
export function patchBody(c: Channel, d: ChannelDraft) {
	const body: Record<string, unknown> = {};
	if (d.name.trim() !== c.name) body.name = d.name.trim();
	if (d.enabled !== c.enabled) body.enabled = d.enabled;
	if (d.is_default !== c.is_default) body.is_default = d.is_default;
	if (d.lang !== c.lang) body.lang = d.lang;
	if (d.tz.trim() !== c.tz) body.tz = d.tz.trim();
	if (isHubBot(c)) return body;
	const config: Record<string, unknown> = {};
	if (d.bot_token.trim()) config.bot_token = d.bot_token.trim();
	if (d.chat_id.trim() !== String(c.config.chat_id ?? '')) config.chat_id = chatValue(d.chat_id);
	if (Object.keys(config).length) body.config = config;
	return body;
}

export type ChannelErrors = Partial<
	Record<'name' | 'bot_token' | 'chat_id' | 'lang' | 'tz' | 'form', string>
>;

/** Maps a failed save to the fields it names; config errors name the key in their message. */
export function channelErrors(e: unknown): ChannelErrors {
	if (!(e instanceof ApiError) || e.code !== 'validation') return { form: errorMessage(e) };
	const out: ChannelErrors = {};
	for (const [key, f] of Object.entries(e.fields)) {
		if (key === 'name' || key === 'lang' || key === 'tz') out[key] = f.message;
		else if (key.includes('bot_token') || f.message.includes('bot_token'))
			out.bot_token = f.message;
		else if (key.includes('chat_id') || f.message.includes('chat_id')) out.chat_id = f.message;
		else out.form = f.message;
	}
	if (!Object.keys(out).length) out.form = e.message;
	return out;
}
