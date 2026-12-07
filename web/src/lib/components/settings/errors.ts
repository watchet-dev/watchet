// Turns an ApiError into UI text (DESIGN.md "Voice": what happened and what to do next).
import { ApiError } from '#lib/api/http.js';
import { t } from '#lib/i18n/index.svelte.js';

/** Codes with their own message under 'settings.error.<code>'. */
const OWN = new Set([
	'password_invalid',
	'confirm_invalid',
	'confirm_required',
	'self_action',
	'not_member',
	'slug_taken',
	'invite_exists',
	'already_member',
	'last_admin',
	'last_developer',
	'workspace_suspended',
	'workspace_deleted',
	'invalid_state',
	'purge_due',
	'url_locked',
	'backup_running',
	'disk_low',
	'busy',
	'validation'
]);

export function errorText(e: unknown): string {
	if (!(e instanceof ApiError)) return t('common.error.internal');
	if (e.isNetwork) return t('common.error.network');
	if (e.code === 'rate_limited') return t('common.error.rate_limited', { s: e.retryAfter || 1 });
	if (OWN.has(e.code)) return t(`settings.error.${e.code}`);
	if (e.code === 'forbidden') return t('common.error.forbidden');
	if (e.code === 'not_found') return t('common.error.not_found');
	return t('common.error.internal');
}

/** Field errors of a 400 `validation`, translated by field error code; empty otherwise. */
export function fieldErrors(e: unknown): Record<string, string> {
	if (!(e instanceof ApiError)) return {};
	const out: Record<string, string> = {};
	for (const [k, f] of Object.entries(e.fields)) out[k] = t(`settings.field.${f.code}`);
	return out;
}
