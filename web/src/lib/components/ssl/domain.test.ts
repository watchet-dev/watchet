import { describe, expect, it } from 'vitest';
import type { DomainState, SSLTarget } from '#lib/api/types/ssl.js';
import { domainReasonKey, domainTone } from './domain.js';

const target = (state: DomainState, days: number | null = null, error = ''): SSLTarget => ({
	id: 't1',
	host: 'www.example.com',
	port: 443,
	enabled: true,
	auto_created: true,
	muted_until_ms: null,
	group_id: null,
	sites: [],
	issuer: null,
	subject: null,
	sans: [],
	serial: null,
	not_before_ms: null,
	not_after_ms: null,
	days_left: null,
	chain_valid: null,
	hostname_ok: null,
	state: 'ok',
	last_checked_ms: null,
	last_ok_ms: null,
	stale: false,
	error: null,
	check_domain: false,
	warn_days: null,
	domain_on: state !== 'off',
	domain: 'example.com',
	domain_expires_ms: null,
	domain_error: error,
	domain_checked_ms: null,
	domain_state: state,
	domain_days_left: days,
	created: 0,
	updated: 0
});

describe('domain expiry', () => {
	it.each([
		['ok', 120, 'ok'],
		['expiring', 30, 'warning'],
		['expiring', 8, 'warning'],
		['expiring', 7, 'danger'],
		['expiring', 0, 'danger'],
		['expired', -3, 'danger'],
		['unknown', null, 'neutral'],
		['skipped', null, 'neutral'],
		['error', null, 'warning'],
		['pending', null, 'neutral'],
		['off', null, 'neutral']
	] as const)('S12-UI-1 a %s domain with %s days left has the %s tone', (state, days, tone) => {
		expect(domainTone(target(state, days), 7)).toBe(tone);
	});

	it.each([
		['ok', '', ''],
		['expiring', '', ''],
		['expired', '', ''],
		['ok', 'rate_limited', 'ssl.domain.reason.rate_limited'],
		['expiring', 'something_new', 'ssl.domain.reason.failed'],
		['off', '', 'ssl.domain.reason.off'],
		['pending', '', 'ssl.domain.reason.pending'],
		['unknown', 'no_date', 'ssl.domain.reason.no_date'],
		['unknown', 'no_service', 'ssl.domain.reason.no_service'],
		['skipped', 'not_public', 'ssl.domain.reason.not_public'],
		['error', 'not_found', 'ssl.domain.reason.not_found'],
		['error', 'rate_limited', 'ssl.domain.reason.rate_limited'],
		['error', 'something_new', 'ssl.domain.reason.failed'],
		['error', '', 'ssl.domain.reason.failed']
	] as const)(
		'S12-UI-1 a %s domain with error "%s" explains itself with %s',
		(state, error, key) => {
			expect(domainReasonKey(target(state, null, error))).toBe(key);
		}
	);
});
