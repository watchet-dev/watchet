import { describe, expect, it } from 'vitest';
import { deliveryError, deliveryErrorKey } from './deliveryErrors.js';

describe('deliveryErrorKey (S9-UI-4)', () => {
	it.each([
		['telegram: 403 Forbidden: bot was blocked by the user', 'blocked'],
		['telegram: 403 Forbidden: bot was kicked from the group chat', 'blocked'],
		['telegram: 401 Unauthorized', 'token'],
		['telegram: 404 Not Found', 'token'],
		['telegram: 400 Bad Request: chat not found', 'chat_not_found'],
		['telegram: 429 Too Many Requests: retry after 5', 'rate_limited'],
		['telegram: Post: dial tcp 192.0.2.1:443: connect: connection refused', 'unreachable'],
		['telegram: Post: context deadline exceeded', 'unreachable'],
		['telegram: 502', 'unreachable'],
		['telegram: the hub bot is not set up', 'hub_bot_off'],
		['telegram: the hub bot changed, reconnect this chat', 'hub_bot_changed'],
		['telegram: the channel settings cannot be read, connect this chat again', 'unreadable'],
		['channel_unavailable', 'channel_unavailable'],
		['offline', 'offline'],
		['rate_limited', 'skip_rate_limited'],
		['collapsed', 'collapsed'],
		['channel_deleted', 'channel_deleted'],
		['test_interrupted', 'test_interrupted'],
		['delivery_unavailable', 'delivery_unavailable'],
		['invalid_message', 'invalid_message'],
		['email_limit_workspace', 'email_limit_workspace'],
		['email_limit_hub', 'email_limit_hub'],
		['email_limit_source', 'email_limit_source']
	])('%s → %s', (raw, key) => {
		expect(deliveryErrorKey(raw)).toBe(`notifications.err.${key}`);
	});

	it.each([
		['webhook: HTTP 429', 'receiver_rate_limited'],
		['ntfy: HTTP 403', 'receiver_denied'],
		['webhook: HTTP 401', 'receiver_denied'],
		['ntfy: HTTP 502', 'receiver_error'],
		['webhook: dial tcp 127.0.0.1:8080: egress: address not allowed', 'address_not_allowed'],
		['webhook: egress: hub addresses unknown', 'hub_addresses_unknown'],
		['ntfy: the channel settings cannot be read', 'settings_unreadable'],
		['email: the channel settings cannot be read', 'settings_unreadable'],
		[
			'webhook: tls: failed to verify certificate: x509: certificate signed by unknown authority',
			'receiver_tls'
		],
		['webhook: dial tcp: lookup hooks.example.com: no such host', 'receiver_unreachable'],
		['ntfy: dial tcp 192.0.2.1:443: connect: connection refused', 'receiver_unreachable'],
		['webhook: context deadline exceeded', 'receiver_unreachable'],
		['email: SMTP is not set up', 'smtp_off'],
		['email: refused 1, 3 of 4 recipients: 550 5.1.1 no such user', 'smtp_refused'],
		['email: the SMTP password cannot be read, enter it again', 'smtp_password'],
		['email: 535 5.7.8 Authentication credentials invalid', 'smtp_auth'],
		['email: the server does not offer STARTTLS', 'smtp_starttls'],
		['email: tls: failed to verify certificate: x509: certificate is valid for a.test', 'smtp_tls'],
		['email: dial tcp 192.0.2.1:587: i/o timeout', 'smtp_unreachable']
	])('S15-UI-4 %s → %s', (raw, key) => {
		expect(deliveryErrorKey(raw)).toBe(`notifications.err.${key}`);
	});

	it.each([
		['slack: HTTP 429', 'receiver_rate_limited'],
		['discord: HTTP 403', 'receiver_denied'],
		['googlechat: HTTP 503', 'receiver_error'],
		['pushover: HTTP 500', 'receiver_error'],
		['pushover: the channel settings cannot be read', 'settings_unreadable'],
		['discord: dial tcp: lookup discord.com: no such host', 'receiver_unreachable'],
		['slack: tls: failed to verify certificate: x509: expired', 'receiver_tls']
	])('S16-SL-3 S16-DC-3 S16-GC-3 %s → %s', (raw, key) => {
		expect(deliveryErrorKey(raw)).toBe(`notifications.err.${key}`);
	});

	it('S16-PO-3 shows a Pushover refusal with its own text', () => {
		expect(deliveryErrorKey('pushover: HTTP 400 user identifier is invalid')).toBeNull();
		expect(deliveryErrorKey('pushover: HTTP 429 monthly message limit reached')).toBeNull();
	});

	it.each([
		['email: 550 5.1.1 mailbox unavailable', 'smtp_answer', '550 5.1.1 mailbox unavailable'],
		['email: 451 4.3.0 try again later', 'smtp_answer', '451 4.3.0 try again later'],
		[
			'telegram: 400 Bad Request: message is too long',
			'telegram_answer',
			'400 Bad Request: message is too long'
		],
		['email: refused 2 of 3 recipients: 550 gone', 'smtp_refused', '550 gone']
	])('keeps the answer of the service: %s', (raw, key, answer) => {
		expect(deliveryErrorKey(raw)).toBe(`notifications.err.${key}`);
		expect(deliveryError(raw)).toContain(answer);
	});

	it('leaves other texts as they came', () => {
		expect(deliveryErrorKey('webhook: HTTP 404')).toBeNull();
		expect(deliveryErrorKey('telegram: invalid chat_id')).toBeNull();
		expect(deliveryErrorKey('telegram: unknown config field')).toBeNull();
		expect(deliveryErrorKey('telegram: could not encode request')).toBeNull();
		expect(deliveryErrorKey('telegram: 200 unexpected result')).toBeNull();
		expect(deliveryErrorKey('')).toBeNull();
	});
});
