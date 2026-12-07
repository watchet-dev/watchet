// User-facing text for an ApiError of the Sites and SSL routes: the area's own codes, then the
// shared messages.
import type { ApiError } from '#lib/api/http.js';
import { errorMessage } from '#lib/components/common/errors.js';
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
	if (!e.isNetwork && AREA_CODES.has(e.code)) return t(`sites.error.${e.code}`);
	return errorMessage(e);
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
