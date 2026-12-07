// User-facing text for an ApiError of the Sites and SSL routes.
import type { ApiError } from '#lib/api/http.js';
import { t } from '#lib/i18n/index.svelte.js';

const AREA_CODES = new Set([
	'site_paused',
	'ssl_target_exists',
	'ssl_target_linked',
	'ssl_disabled',
	'check_timeout',
	'quota_exceeded'
]);

export function errorText(e: ApiError): string {
	if (e.isNetwork) return t('common.error.network');
	if (e.code === 'rate_limited') return t('common.error.rate_limited', { s: e.retryAfter || 60 });
	if (e.status === 403) return t('common.error.forbidden');
	if (e.status === 404) return t('common.error.not_found');
	if (AREA_CODES.has(e.code)) return t(`sites.error.${e.code}`);
	if (e.status >= 500) return t('common.error.internal');
	return e.message;
}

/** Field errors of a 400 `validation`, as text per field name. */
export function fieldErrors(e: ApiError): Record<string, string> {
	const out: Record<string, string> = {};
	for (const [k, f] of Object.entries(e.fields)) {
		const key = `sites.field_error.${f.code}`;
		const s = t(key);
		out[k] = s === key ? f.message : s;
	}
	return out;
}
