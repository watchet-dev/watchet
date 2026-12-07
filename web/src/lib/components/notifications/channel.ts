// Channel form logic: draft ↔ request bodies (S1-API-2, S1-API-3) and field errors.
import { ApiError } from '#lib/api/http.js';
import type { Channel } from '#lib/api/types/notifications.js';
import { errorMessage } from '#lib/utils/errors.js';

export type ChannelDraft = {
	name: string;
	bot_token: string;
	chat_id: string;
	enabled: boolean;
	is_default: boolean;
};

export const emptyDraft = (): ChannelDraft => ({
	name: '',
	bot_token: '',
	chat_id: '',
	enabled: true,
	is_default: true
});

export const draftOf = (c: Channel): ChannelDraft => ({
	name: c.name,
	bot_token: '',
	chat_id: String(c.config.chat_id ?? ''),
	enabled: c.enabled,
	is_default: c.is_default
});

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
	config: { bot_token: d.bot_token.trim(), chat_id: chatValue(d.chat_id) }
});

/** Only what changed; the token is sent only when a new one was typed, so the stored one stays. */
export function patchBody(c: Channel, d: ChannelDraft) {
	const body: Record<string, unknown> = {};
	if (d.name.trim() !== c.name) body.name = d.name.trim();
	if (d.enabled !== c.enabled) body.enabled = d.enabled;
	if (d.is_default !== c.is_default) body.is_default = d.is_default;
	const config: Record<string, unknown> = {};
	if (d.bot_token.trim()) config.bot_token = d.bot_token.trim();
	if (d.chat_id.trim() !== String(c.config.chat_id ?? '')) config.chat_id = chatValue(d.chat_id);
	if (Object.keys(config).length) body.config = config;
	return body;
}

export type ChannelErrors = Partial<Record<'name' | 'bot_token' | 'chat_id' | 'form', string>>;

/** Maps a failed save to the fields it names; config errors name the key in their message. */
export function channelErrors(e: unknown): ChannelErrors {
	if (!(e instanceof ApiError) || e.code !== 'validation') return { form: errorMessage(e) };
	const out: ChannelErrors = {};
	for (const [key, f] of Object.entries(e.fields)) {
		if (key === 'name') out.name = f.message;
		else if (key.includes('bot_token') || f.message.includes('bot_token'))
			out.bot_token = f.message;
		else if (key.includes('chat_id') || f.message.includes('chat_id')) out.chat_id = f.message;
		else out.form = f.message;
	}
	if (!Object.keys(out).length) out.form = e.message;
	return out;
}
