// One user-facing message per ApiError (DESIGN.md "Voice": what happened, what to do next).
import { ApiError } from '#lib/api/http.js';
import { t } from '#lib/i18n/index.svelte.js';

export function errorMessage(e: unknown): string {
	if (!(e instanceof ApiError)) return t('common.error.internal');
	if (e.isNetwork) return t('common.error.network');
	switch (e.code) {
		case 'rate_limited':
			return t('common.error.rate_limited', { s: e.retryAfter || 1 });
		case 'forbidden':
			return t('common.error.forbidden');
		case 'not_found':
			return t('common.error.not_found');
		case 'internal':
			return t('common.error.internal');
	}
	// 4xx messages from the hub are written for people (03-api.md, "Error codes").
	return e.status >= 500 ? t('common.error.internal') : e.message;
}

/** First message per field of a 400 `validation`, keyed by field name. */
export function fieldErrors(e: unknown): Record<string, string> {
	if (!(e instanceof ApiError) || e.code !== 'validation') return {};
	return Object.fromEntries(Object.entries(e.fields).map(([k, v]) => [k, v.message]));
}
