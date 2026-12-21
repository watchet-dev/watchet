// One user-facing message per ApiError (DESIGN.md "Voice": what happened, what to do next).
//
// Lookup order for a code: `<scope>.error.<code>` (an area's own text, e.g. scope 'settings'),
// then `common.error.<code>`, then the hub's message for a 4xx (written for people, 03-api.md
// "Error codes"); a 5xx or a non-ApiError reads as an internal error.
import { ApiError } from '#lib/api/http.js';
import { has, t } from '#lib/i18n/index.svelte.js';

export function errorMessage(e: unknown, scope?: string): string {
	if (!(e instanceof ApiError)) return t('common.error.internal');
	if (e.isNetwork) return t('common.error.network');
	if (e.code === 'rate_limited' || e.status === 429)
		return t('common.error.rate_limited', { s: e.retryAfter || 1 });
	if (scope && has(`${scope}.error.${e.code}`)) return t(`${scope}.error.${e.code}`);
	if (e.code && has(`common.error.${e.code}`)) return t(`common.error.${e.code}`);
	if (e.status === 403) return t('common.error.forbidden');
	if (e.status === 404) return t('common.error.not_found');
	return e.status >= 500 ? t('common.error.internal') : e.message;
}

/**
 * First message per field of a 400 `validation`, keyed by field name: `<scope>.field.<code>`,
 * then `common.field.<code>`, then the hub's message.
 */
export function fieldErrors(e: unknown, scope?: string): Record<string, string> {
	if (!(e instanceof ApiError)) return {};
	const out: Record<string, string> = {};
	// The Group field of every form takes its texts from the groups catalog (S17-UI-2).
	for (const [k, f] of Object.entries(e.fields))
		out[k] = fieldMessage(f.code, f.message, k === 'group_id' ? 'groups' : scope);
	return out;
}

/** Text of one field error code (also for checks done in the browser before sending). */
export function fieldMessage(code: string, fallback = '', scope?: string): string {
	if (scope && has(`${scope}.field.${code}`)) return t(`${scope}.field.${code}`);
	if (has(`common.field.${code}`)) return t(`common.field.${code}`);
	return fallback || t('common.field.invalid');
}
