// Stage 2 SSL target types: docs/spec/impl/stage-2/03-api.md, "Types". Times are unix ms.

export type SSLState = 'pending' | 'error' | 'expired' | 'invalid' | 'expiring' | 'ok';

/** Domain expiry of a target: docs/spec/impl/stage-12/00-domain-expiry.md, S12-API-1. */
export type DomainState =
	'off' | 'pending' | 'ok' | 'expiring' | 'expired' | 'unknown' | 'skipped' | 'error';

export type SSLTarget = {
	id: string;
	host: string;
	port: number;
	enabled: boolean;
	auto_created: boolean;
	muted_until_ms: number | null;
	/**
	 * The group of the target; of an automatic one, the group all its sites share, else null (read only).
	 */
	group_id: string | null;
	sites: { id: string; name: string }[];
	issuer: string | null;
	subject: string | null;
	sans: string[];
	serial: string | null;
	not_before_ms: number | null;
	not_after_ms: number | null;
	/** null without a certificate. */
	days_left: number | null;
	chain_valid: boolean | null;
	hostname_ok: boolean | null;
	state: SSLState;
	last_checked_ms: number | null;
	last_ok_ms: number | null;
	stale: boolean;
	error: string | null;
	/** The target's own switch; always false on an automatic target, which follows its sites. */
	check_domain: boolean;
	/** The domain check runs: its own switch or a linked site's (S12-CFG-1). */
	domain_on: boolean;
	/** Its own days before expiry to warn from, null for the common ones (S23-WRN-1). */
	warn_days: number | null;
	/** The registered domain found, '' before the first answer. */
	domain: string;
	domain_expires_ms: number | null;
	/** A code of S12-API-1, '' without one. */
	domain_error: string;
	domain_checked_ms: number | null;
	domain_state: DomainState;
	domain_days_left: number | null;
	created: number;
	updated: number;
};

/**
 * Writable on create (S2-API-12); PATCH takes all but the host and the port, for an
 * automatic target `enabled` and `warn_days` only.
 */
export type SSLDraft = {
	host: string;
	port: number;
	enabled: boolean;
	muted_until_ms: number | null;
	check_domain: boolean;
	warn_days: number | null;
	group_id: string | null;
};
