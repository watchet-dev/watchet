// Admin → Settings → Email (S15-SMTP-1, S15-UI-3): the form's draft, the PUT body and field errors.
import { ApiError } from '#lib/api/http.js';
import type { SMTPSettings } from '#lib/api/types/admin.js';
import { has, t } from '#lib/i18n/index.svelte.js';
import { errorMessage, fieldMessage } from '#lib/utils/errors.js';

export type Security = SMTPSettings['security'];

export type SMTPDraft = {
	host: string;
	port: number | null;
	security: Security;
	user: string;
	/** A new password; empty keeps the stored one. */
	password: string;
	from: string;
	daily_limit: number | null;
};

/** The port each security mode usually runs on. */
export const DEFAULT_PORTS: Record<Security, number> = { starttls: 587, tls: 465 };

/** The hub's daily limit accepts 0 to this (S15-SMTP-1). */
export const DAILY_LIMIT_MAX = 10_000;

export const smtpDraft = (s: SMTPSettings): SMTPDraft => ({
	host: s.host,
	port: s.port,
	security: s.security,
	user: s.user,
	password: '',
	from: s.from,
	daily_limit: s.daily_limit
});

/** The port after switching the security mode: a default port follows the mode, another one stays. */
export function portFor(security: Security, port: number | null): number | null {
	const isDefault = port === null || Object.values(DEFAULT_PORTS).includes(port);
	return isDefault ? DEFAULT_PORTS[security] : port;
}

/** The PUT body: the password only when one was typed, so the stored one stays. */
export function smtpBody(d: SMTPDraft) {
	return {
		host: d.host.trim(),
		port: d.port ?? 0,
		security: d.security,
		user: d.user.trim(),
		...(d.password ? { password: d.password } : {}),
		from: d.from.trim(),
		daily_limit: d.daily_limit ?? -1
	};
}

const FIELDS = ['host', 'port', 'security', 'user', 'password', 'from', 'daily_limit'] as const;

export type SMTPErrors = Partial<Record<(typeof FIELDS)[number] | 'form', string>>;

const isField = (k: string): k is (typeof FIELDS)[number] => FIELDS.some((f) => f === k);

/** A failed save as messages by field: a field's own text, then the common one, then the hub's. */
export function smtpErrors(e: unknown): SMTPErrors {
	if (!(e instanceof ApiError) || e.code !== 'validation')
		return { form: errorMessage(e, 'admin.smtp') };
	const out: SMTPErrors = {};
	for (const [k, f] of Object.entries(e.fields)) {
		const key = `admin.smtp.err.${k}.${f.code}`;
		out[isField(k) ? k : 'form'] = has(key) ? t(key) : fieldMessage(f.code, f.message);
	}
	return out;
}
