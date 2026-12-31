// Known delivery errors, stored by the hub as stable English texts, shown translated (S9-UI-4,
// S15-UI-4, S16-SL-3, S16-PO-3). An answer of Telegram or a mail server the hub does not know keeps its own words
// behind a translated start. Anything else is shown as it came.
import { t } from '#lib/i18n/index.svelte.js';

const SKIP_CODES = new Set([
	'channel_unavailable',
	'offline',
	'collapsed',
	'channel_deleted',
	'test_interrupted',
	'delivery_unavailable',
	'invalid_message',
	'email_limit_workspace',
	'email_limit_hub',
	'email_limit_source'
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

// Webhook, ntfy, the chat webhooks and Pushover: "<type>: HTTP <status>" for an answer, "<type>: <cause>"
// for a transport failure. A Pushover refusal carries Pushover's own text and is shown as it came.
const RECEIVER: [RegExp, string][] = [
	[/^(webhook|ntfy|slack|discord|googlechat|pushover): HTTP 429$/, 'receiver_rate_limited'],
	[/^(webhook|ntfy|slack|discord|googlechat): HTTP (401|403)$/, 'receiver_denied'],
	[/^(webhook|ntfy|slack|discord|googlechat|pushover): HTTP 5\d\d$/, 'receiver_error'],
	[
		/^(webhook|ntfy|slack|discord|googlechat|pushover): .*address not allowed/,
		'address_not_allowed'
	],
	[
		/^(webhook|ntfy|slack|discord|googlechat|pushover): egress: hub addresses unknown$/,
		'hub_addresses_unknown'
	],
	[
		/^(webhook|ntfy|email|slack|discord|googlechat|pushover): the channel settings cannot be read/,
		'settings_unreadable'
	],
	[/^(webhook|ntfy|slack|discord|googlechat|pushover): (tls|x509): /, 'receiver_tls'],
	[
		/^(webhook|ntfy|slack|discord|googlechat|pushover): (dial |lookup |read |write |EOF|context deadline exceeded|.*i\/o timeout)/,
		'receiver_unreachable'
	]
];

// Sent, with some recipients left out: their numbers in the channel, how many it has, the server's answer (S15-MAIL-4).
const REFUSED = /^email: refused ([\d, ]+) of (\d+) recipients: (.*)$/s;

// Email: "email: <code> <server text>" for an answer of the mail server, else the hub's own text.
const EMAIL: [RegExp, string][] = [
	[REFUSED, 'smtp_refused'],
	[/^email: SMTP is not set up$/, 'smtp_off'],
	[/^email: the SMTP password cannot be read/, 'smtp_password'],
	[/^email: 535 /, 'smtp_auth'],
	[/^email: the server does not offer STARTTLS$/, 'smtp_starttls'],
	[/^email: (tls|x509): /, 'smtp_tls'],
	[
		/^email: (dial |lookup |read |write |EOF|context deadline exceeded|.*i\/o timeout)/,
		'smtp_unreachable'
	]
];

// An answer of Telegram or the mail server without a text of its own: the service is named, its answer stays as it came.
const ANSWERS: [RegExp, string][] = [
	[/^telegram: ([45]\d\d\b.*)$/s, 'telegram_answer'],
	[/^email: ([45]\d\d .*)$/s, 'smtp_answer']
];

const PATTERNS = [...TELEGRAM, ...RECEIVER, ...EMAIL, ...ANSWERS];

/** The catalog key of a known error, or null to show the text as it is. */
export function deliveryErrorKey(raw: string): string | null {
	if (raw === 'rate_limited') return 'notifications.err.skip_rate_limited';
	if (SKIP_CODES.has(raw)) return `notifications.err.${raw}`;
	for (const [pattern, key] of PATTERNS) if (pattern.test(raw)) return `notifications.err.${key}`;
	return null;
}

/** A delivery error in the UI language when the hub's text is a known one. */
export function deliveryError(raw: string): string {
	const key = deliveryErrorKey(raw);
	if (!key) return raw;
	const [, n = '', of = '', refusal = ''] = REFUSED.exec(raw) ?? [];
	const answer = ANSWERS.map(([pattern]) => pattern.exec(raw)?.[1]).find(Boolean);
	return t(key, { n, of, answer: answer ?? refusal });
}
