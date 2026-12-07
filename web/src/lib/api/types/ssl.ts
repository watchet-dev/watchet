// Stage 2 SSL target types: docs/spec/impl/stage-2/03-api.md, "Types". Times are unix ms.

export type SSLState = 'pending' | 'error' | 'expired' | 'invalid' | 'expiring' | 'ok';

export type SSLTarget = {
	id: string;
	host: string;
	port: number;
	enabled: boolean;
	auto_created: boolean;
	muted_until_ms: number | null;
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
	created: number;
	updated: number;
};

/** Writable on create (S2-API-12); PATCH takes `enabled` and `muted_until_ms` only. */
export type SSLDraft = {
	host: string;
	port: number;
	enabled: boolean;
	muted_until_ms: number | null;
};
