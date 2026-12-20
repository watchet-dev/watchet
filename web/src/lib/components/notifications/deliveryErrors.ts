// Known delivery errors, stored by the hub as stable English texts, shown translated (S9-UI-4).
// Anything else (a Telegram description the hub does not know) is shown as it came.
import { t } from '#lib/i18n/index.svelte.js';

const SKIP_CODES = new Set([
	'channel_unavailable',
	'offline',
	'collapsed',
	'channel_deleted',
	'test_interrupted',
	'delivery_unavailable',
	'invalid_message'
]);

const TELEGRAM: [RegExp, string][] = [
	[/^telegram: 403\b/, 'blocked'],
	[/^telegram: (401|404)\b/, 'token'],
	[/^telegram: 400\b.*chat not found/i, 'chat_not_found'],
	[/^telegram: 429\b/, 'rate_limited'],
	[/^telegram: 5\d\d\b/, 'unreachable'],
	[/^telegram: the hub bot is not set up$/, 'hub_bot_off'],
	[/^telegram: the hub bot changed/, 'hub_bot_changed'],
	[/^telegram: the channel settings cannot be read/, 'unreadable'],
	// A transport failure, always wrapped by the HTTP client: "telegram: Post: dial tcp …", a timeout.
	[/^telegram: Post\b/, 'unreachable']
];

/** The catalog key of a known error, or null to show the text as it is. */
export function deliveryErrorKey(raw: string): string | null {
	if (raw === 'rate_limited') return 'notifications.err.skip_rate_limited';
	if (SKIP_CODES.has(raw)) return `notifications.err.${raw}`;
	for (const [pattern, key] of TELEGRAM) if (pattern.test(raw)) return `notifications.err.${key}`;
	return null;
}

/** A delivery error in the UI language when the hub's text is a known one. */
export function deliveryError(raw: string): string {
	const key = deliveryErrorKey(raw);
	return key ? t(key) : raw;
}
