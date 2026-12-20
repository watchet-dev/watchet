import { describe, expect, it } from 'vitest';
import { deliveryErrorKey } from './deliveryErrors.js';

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
		['invalid_message', 'invalid_message']
	])('%s → %s', (raw, key) => {
		expect(deliveryErrorKey(raw)).toBe(`notifications.err.${key}`);
	});

	it('leaves other texts as they came', () => {
		expect(deliveryErrorKey('telegram: 400 Bad Request: message is too long')).toBeNull();
		expect(deliveryErrorKey('telegram: invalid chat_id')).toBeNull();
		expect(deliveryErrorKey('telegram: unknown config field')).toBeNull();
		expect(deliveryErrorKey('telegram: could not encode request')).toBeNull();
		expect(deliveryErrorKey('telegram: 200 unexpected result')).toBeNull();
		expect(deliveryErrorKey('')).toBeNull();
	});
});
