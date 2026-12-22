import { describe, expect, it } from 'vitest';
import { ApiError } from '#lib/api/http.js';
import type { Channel, TelegramLink } from '#lib/api/types/notifications.js';
import {
	addresses,
	channelErrors,
	channelTarget,
	createBody,
	draftOf,
	emptyDraft,
	freshSecret,
	isChat,
	isHubBot,
	linkBody,
	linkNotice,
	patchBody,
	telegramURL,
	withType,
	withValue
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
	created_by: null,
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

const base = {
	enabled: true,
	is_default: false,
	lang: 'en' as const,
	tz: 'UTC',
	last_status: '',
	last_error: '',
	last_sent_ms: null,
	created_by: null,
	created: 1,
	updated: 1
};
const hook: Channel = {
	...base,
	id: 'w1',
	name: 'Hook',
	type: 'webhook',
	config: {
		url: 'https://hooks.example.com/in',
		method: 'POST',
		headers: { Authorization: '••••c0de', 'X-Team': '••••' },
		secret: '••••AbCd'
	}
};
const push: Channel = {
	...base,
	id: 'n1',
	name: 'Phone',
	type: 'ntfy',
	config: { url: 'https://ntfy.sh', topic: 'ops-alerts', token: '••••9f00' }
};
const mail: Channel = {
	...base,
	id: 'e1',
	name: 'Mail',
	type: 'email',
	config: { to: ['ops@example.com', 'dev@example.com'] }
};

describe('Stage 15 channel drafts (S15-CH-1, S15-UI-2)', () => {
	it('starts an ntfy channel on the public server and a webhook with an empty URL', () => {
		const d = emptyDraft('en', 'UTC');
		expect(withType(d, 'ntfy')).toMatchObject({ type: 'ntfy', url: 'https://ntfy.sh' });
		expect(withType({ ...d, url: 'x' }, 'webhook')).toMatchObject({ type: 'webhook', url: '' });
		expect(withType(d, 'own').type).toBe('telegram');
	});

	it('creates each type with its own config', () => {
		const d = { ...emptyDraft('en', 'UTC'), name: 'X' };
		const rows = draftOf(hook).headers;
		expect(
			createBody({ ...d, type: 'webhook', url: ' https://h.example.com ', headers: rows }).config
		).toEqual({
			url: 'https://h.example.com',
			method: 'POST',
			headers: { Authorization: '••••c0de', 'X-Team': '••••' }
		});
		expect(
			createBody({ ...d, type: 'ntfy', url: 'https://ntfy.sh', topic: ' t1 ' }).config
		).toEqual({ url: 'https://ntfy.sh', topic: 't1' });
		expect(
			createBody({ ...d, type: 'ntfy', url: 'https://ntfy.sh', topic: 't1', token: 'tk' }).config
		).toEqual({ url: 'https://ntfy.sh', topic: 't1', token: 'tk' });
		expect(createBody({ ...d, type: 'email', to: 'a@example.com, b@example.com' }).config).toEqual({
			to: ['a@example.com', 'b@example.com']
		});
	});

	it.each([
		['', []],
		['  ', []],
		['a@example.com', ['a@example.com']],
		[
			'a@example.com,b@example.com;c@example.com',
			['a@example.com', 'b@example.com', 'c@example.com']
		],
		['a@example.com\n\n b@example.com ,', ['a@example.com', 'b@example.com']]
	])('addresses(%j) → %j', (typed, want) => {
		expect(addresses(typed)).toEqual(want);
	});

	it('sends nothing for an unchanged channel of each type', () => {
		for (const c of [hook, push, mail]) expect(patchBody(c, draftOf(c))).toEqual({});
	});

	it('sends the whole header set when a header changes, masked values as they came', () => {
		const d = draftOf(hook);
		d.headers = d.headers.filter((h) => h.name !== 'X-Team');
		d.headers.push({ id: 99, name: 'X-New', value: 'v' });
		expect(patchBody(hook, { ...d, method: 'PUT' })).toEqual({
			config: { method: 'PUT', headers: { Authorization: '••••c0de', 'X-New': 'v' } }
		});
	});

	it('sends an ntfy token only when a new one was typed or it is removed', () => {
		expect(patchBody(push, { ...draftOf(push), topic: 'other' })).toEqual({
			config: { topic: 'other' }
		});
		expect(patchBody(push, { ...draftOf(push), token: ' new ' })).toEqual({
			config: { token: 'new' }
		});
		expect(patchBody(push, { ...draftOf(push), token: 'typed', clear_token: true })).toEqual({
			config: { token: '' }
		});
	});

	it('sends the recipients when the list changed', () => {
		expect(patchBody(mail, { ...draftOf(mail), to: 'dev@example.com ops@example.com' })).toEqual({
			config: { to: ['dev@example.com', 'ops@example.com'] }
		});
	});

	it.each([
		[hook, 'hooks.example.com/…'],
		[
			{ ...hook, config: { ...hook.config, url: 'http://192.0.2.10:8080/in?token=abc' } },
			'192.0.2.10:8080/…'
		],
		[{ ...hook, config: { ...hook.config, url: 'not an address' } }, ''],
		[push, 'ntfy.sh/…'],
		[mail, 'ops@example.com, dev@example.com'],
		[own, '-1001'],
		[hub, 'Ann']
	])('channelTarget(%#) → %s', (c, want) => {
		expect(channelTarget(c)).toBe(want);
	});

	it('survives a config the hub cannot read', () => {
		const unreadable: Channel[] = [
			{ ...base, id: 'w9', name: 'Hook', type: 'webhook', config: {} },
			{ ...base, id: 'n9', name: 'Phone', type: 'ntfy', config: {} },
			{ ...base, id: 'e9', name: 'Mail', type: 'email', config: {} }
		];
		for (const c of unreadable) {
			expect(channelTarget(c)).toBe('');
			expect(patchBody(c, draftOf(c))).toEqual({});
		}
	});

	it('shows the webhook secret only from the answer that created or replaced it', () => {
		expect(freshSecret(hook)).toBe('');
		const secret = 'Zm9vYmFyYmF6cXV4cXV1eGNvcmdlZ3JhdWx0Z2FycGx5';
		expect(freshSecret({ ...hook, config: { ...hook.config, secret } })).toBe(secret);
		expect(freshSecret(push)).toBe('');
	});

	it('maps config errors to the fields of the form', () => {
		const err = new ApiError(400, 'validation', 'invalid fields', {
			'config.to': { code: 'duplicate', message: 'to: a@example.com is listed twice' },
			'config.topic': { code: 'required', message: 'topic is required' },
			name: { code: 'required', message: 'name is required' }
		});
		expect(channelErrors(err, 'email')).toEqual({
			to: 'An address is listed twice.',
			topic: 'Required',
			name: 'name is required'
		});
		const whole = new ApiError(400, 'validation', 'invalid fields', {
			config: { code: 'invalid', message: 'webhook: unknown config field x' }
		});
		expect(channelErrors(whole, 'webhook').form).toBe('Invalid value');
	});

	it('asks for the secrets again when the address moves to another host', () => {
		const hook = new ApiError(400, 'validation', 'invalid fields', {
			'config.headers': { code: 'reenter', message: 'headers: send the value of X again' }
		});
		expect(channelErrors(hook, 'webhook')).toEqual({
			headers: 'The address is on another host now: enter the header values again.'
		});
		const push = new ApiError(400, 'validation', 'invalid fields', {
			'config.token': { code: 'reenter', message: 'token: send it again' }
		});
		expect(channelErrors(push, 'ntfy')).toEqual({
			token: 'The server changed: enter the token again or remove it.'
		});
	});

	it('explains a refused email channel without SMTP settings', () => {
		const err = new ApiError(409, 'smtp_off', 'the hub has no SMTP settings');
		expect(channelErrors(err, 'email').form).toBe(
			'This hub cannot send email yet. An administrator sets up SMTP in Admin → Settings.'
		);
	});

	it('keeps the Telegram field mapping', () => {
		const err = new ApiError(400, 'validation', 'invalid fields', {
			config: { code: 'invalid', message: 'chat_id: expected a number or @name' }
		});
		expect(channelErrors(err)).toEqual({ chat_id: 'chat_id: expected a number or @name' });
	});
});

const slack: Channel = {
	...base,
	id: 's1',
	name: 'Ops',
	type: 'slack',
	config: { host: 'hooks.slack.com' }
};
const discord: Channel = { ...slack, id: 'd1', type: 'discord', config: { host: 'discord.com' } };
const pushover: Channel = {
	...base,
	id: 'p1',
	name: 'Phones',
	type: 'pushover',
	config: { token: '••••3hZ7', user: '••••VRsG', emergency: true, retry_s: 120, expire_s: 7200 }
};
const token = 'azGDORePK8gMaC0QOYAMyEEuzJnyUi';
const user = 'uQiRzpo4DXghDmr9QzzfQu27cmVRsG';

describe('Stage 16 channel drafts (S16-CH-1, S16-CH-2)', () => {
	it('S16-CH-1 creates each chat type with its URL and Pushover with its keys', () => {
		const d = { ...emptyDraft('en', 'UTC'), name: 'X' };
		for (const type of ['slack', 'discord', 'googlechat'] as const) {
			const draft = withType({ ...d, url: 'old' }, type);
			expect(draft).toMatchObject({ type, url: '' });
			expect(createBody({ ...draft, url: ' https://chat.example.com/hook ' }).config).toEqual({
				url: 'https://chat.example.com/hook'
			});
		}
		expect(createBody({ ...withType(d, 'pushover'), token: ` ${token} `, user }).config).toEqual({
			token,
			user,
			emergency: false,
			retry_s: 60,
			expire_s: 3600
		});
	});

	it('S16-CH-2 keeps a stored chat URL and Pushover keys unless new ones are typed', () => {
		expect(draftOf(slack)).toMatchObject({ type: 'slack', url: '' });
		expect(draftOf(pushover)).toMatchObject({
			token: '',
			user: '',
			emergency: true,
			retry_s: 120,
			expire_s: 7200
		});
		for (const c of [slack, pushover]) expect(patchBody(c, draftOf(c))).toEqual({});
		expect(patchBody(slack, { ...draftOf(slack), url: ' https://chat.example.com/new ' })).toEqual({
			config: { url: 'https://chat.example.com/new' }
		});
		expect(patchBody(pushover, { ...draftOf(pushover), user })).toEqual({ config: { user } });
		expect(
			patchBody(pushover, { ...draftOf(pushover), token, emergency: false, retry_s: 30 })
		).toEqual({ config: { token, emergency: false, retry_s: 30 } });
	});

	it.each([
		[slack, 'hooks.slack.com/…'],
		[discord, 'discord.com/…'],
		[pushover, '••••VRsG'],
		[{ ...slack, config: {} }, ''],
		[{ ...pushover, config: {} }, '']
	])('S16-CH-2 channelTarget(%#) → %s', (c, want) => {
		expect(channelTarget(c)).toBe(want);
	});

	it.each([
		['slack', true],
		['discord', true],
		['googlechat', true],
		['pushover', false],
		['webhook', false]
	] as const)('isChat(%s) → %s', (type, want) => {
		expect(isChat(type)).toBe(want);
	});

	it.each([
		[[30, 60, 120], 60, [30, 60, 120]],
		[[30, 60, 120], 45, [30, 45, 60, 120]],
		[[900, 1800], 9000, [900, 1800, 9000]]
	])('S16-PO-1 withValue(%j, %d) → %j', (choices, value, want) => {
		expect(withValue(choices, value)).toEqual(want);
	});

	it('S16-PO-1 maps config errors to the fields, with the texts of the type', () => {
		const err = new ApiError(400, 'validation', 'invalid fields', {
			'config.token': { code: 'invalid', message: 'token: expected 30 letters and digits' },
			'config.user': { code: 'required', message: 'user is required' },
			'config.retry_s': { code: 'above_expire', message: 'retry_s: not above expire_s' }
		});
		expect(channelErrors(err, 'pushover')).toEqual({
			token: 'An application token is 30 letters and digits.',
			user: 'Required',
			retry_s: 'The interval cannot be longer than the limit.'
		});
		const ntfy = new ApiError(400, 'validation', 'invalid fields', {
			'config.token': { code: 'invalid', message: 'token: printable characters' }
		});
		expect(channelErrors(ntfy, 'ntfy')).toEqual({ token: 'Printable characters without spaces.' });
		const discord = new ApiError(400, 'validation', 'invalid fields', {
			'config.url': { code: 'discord_url', message: 'url: expected a Discord webhook URL' }
		});
		expect(channelErrors(discord, 'discord')).toEqual({
			url: 'Paste the webhook URL Discord gives: https://discord.com/api/webhooks/…'
		});
	});
});
