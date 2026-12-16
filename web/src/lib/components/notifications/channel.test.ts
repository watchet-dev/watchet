import { describe, expect, it } from 'vitest';
import type { Channel, TelegramLink } from '#lib/api/types/notifications.js';
import {
	createBody,
	draftOf,
	emptyDraft,
	isHubBot,
	linkBody,
	linkNotice,
	patchBody,
	telegramURL
} from './channel.js';

const own: Channel = {
	id: 'c1',
	name: 'Ops',
	type: 'telegram',
	enabled: true,
	is_default: true,
	lang: 'en',
	tz: 'UTC',
	config: { bot_token: '••••9876', chat_id: '-1001' },
	last_status: '',
	last_error: '',
	last_sent_ms: null,
	created: 1,
	updated: 1
};
const hub: Channel = {
	...own,
	id: 'c2',
	name: 'Ann',
	config: { hub_bot: true, chat_id: '42', chat_title: 'Ann' }
};

describe('channel drafts (S9-CH-1, S9-CH-2)', () => {
	it('starts with the language and time zone of the account', () => {
		const d = emptyDraft('ru', 'Europe/Moscow');
		expect(d.lang).toBe('ru');
		expect(d.tz).toBe('Europe/Moscow');
		expect(createBody({ ...d, name: ' Ops ', bot_token: 't', chat_id: '-5' })).toEqual({
			name: 'Ops',
			type: 'telegram',
			enabled: true,
			is_default: true,
			lang: 'ru',
			tz: 'Europe/Moscow',
			config: { bot_token: 't', chat_id: -5 }
		});
	});

	it('sends a changed language and time zone only', () => {
		expect(patchBody(own, draftOf(own))).toEqual({});
		expect(patchBody(own, { ...draftOf(own), lang: 'ru', tz: 'Asia/Tokyo' })).toEqual({
			lang: 'ru',
			tz: 'Asia/Tokyo'
		});
	});

	it('never sends the config of a hub bot channel', () => {
		expect(isHubBot(hub)).toBe(true);
		expect(isHubBot(own)).toBe(false);
		const d = { ...draftOf(hub), name: 'Team', chat_id: '7', bot_token: 'x' };
		expect(patchBody(hub, d)).toEqual({ name: 'Team' });
	});

	it('builds a link request from the draft', () => {
		const d = { ...emptyDraft('en', 'UTC'), name: '  ', is_default: false };
		expect(linkBody(d, true)).toEqual({
			name: '',
			lang: 'en',
			tz: 'UTC',
			enabled: true,
			is_default: false,
			group: true
		});
	});
});

describe('hub bot links (S9-LNK-1, S9-LNK-2)', () => {
	const link: TelegramLink = {
		id: 'l1',
		bot: 'watchet_bot',
		group: false,
		expires_ms: 1,
		state: 'waiting',
		error: '',
		channel_id: null
	};

	it.each([
		['https://t.me/watchet_bot?start=abc', 'https://t.me/watchet_bot?start=abc'],
		['http://t.me/watchet_bot?start=abc', undefined],
		['javascript:alert(1)', undefined],
		['https://t.me.example.test/x', undefined],
		[undefined, undefined]
	])('telegramURL(%s) → %s', (url, want) => {
		expect(telegramURL(url)).toBe(want);
	});

	it.each([
		[link, 'notifications.link.waiting_private'],
		[{ ...link, group: true }, 'notifications.link.waiting_group'],
		[{ ...link, state: 'expired' as const }, 'notifications.link.expired'],
		[{ ...link, state: 'connected' as const, channel_id: 'c9' }, 'notifications.link.connected'],
		[
			{ ...link, state: 'failed' as const, error: 'channel_limit' as const },
			'notifications.link.failed_channel_limit'
		],
		[
			{ ...link, state: 'failed' as const, error: 'forbidden' as const },
			'notifications.link.failed_forbidden'
		]
	])('linkNotice → %s', (l, key) => {
		expect(linkNotice(l)).toBe(key);
	});
});
