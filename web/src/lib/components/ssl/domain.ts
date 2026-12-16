// Domain expiry of an SSL target (docs/spec/impl/stage-12/00-domain-expiry.md): its tone and the
// sentence that explains a state without a date.
import type { SSLTarget } from '#lib/api/types/ssl.js';
import type { Tone } from '#lib/components/common/styles.js';

/**
 * Danger once expired or within the critical days, warning while expiring or when the lookup fails (no
 * alert is raised then, S12-ALR-2), ok with a later date.
 */
export function domainTone(x: SSLTarget, critD: number): Tone {
	switch (x.domain_state) {
		case 'expired':
			return 'danger';
		case 'expiring':
			return x.domain_days_left != null && x.domain_days_left <= critD ? 'danger' : 'warning';
		case 'ok':
			return 'ok';
		case 'error':
			return 'warning';
		default:
			return 'neutral';
	}
}

/** Error codes the hub returns (S12-API-1); another code reads as a generic failure. */
const ERRORS = new Set([
	'no_date',
	'no_service',
	'not_public',
	'not_found',
	'unreachable',
	'timeout',
	'rate_limited',
	'bad_response'
]);

/**
 * The i18n key of the sentence that explains a state: the error code for unknown, skipped and error, the
 * state itself for off and pending. A known date needs none, unless its last refresh failed (S12-LKP-6).
 */
export function domainReasonKey(x: SSLTarget): string {
	switch (x.domain_state) {
		case 'off':
		case 'pending':
			return `ssl.domain.reason.${x.domain_state}`;
		case 'unknown':
		case 'skipped':
		case 'error':
			return errorKey(x.domain_error);
		default:
			return x.domain_error ? errorKey(x.domain_error) : '';
	}
}

const errorKey = (code: string) =>
	ERRORS.has(code) ? `ssl.domain.reason.${code}` : 'ssl.domain.reason.failed';
