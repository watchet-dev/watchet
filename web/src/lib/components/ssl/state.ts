// Status colors of an SSL target.
import type { SSLState, SSLTarget } from '#lib/api/types/ssl.js';
import type { Tone } from '#lib/components/common/styles.js';

/** Days-left tone: danger ≤ critical or expired, warning ≤ warning days, else ok. */
export function sslTone(x: SSLTarget, warnD: number, critD: number): Tone {
	if (x.state === 'expired') return 'danger';
	if (x.days_left == null) return 'neutral';
	if (x.days_left <= critD) return 'danger';
	if (x.days_left <= warnD) return 'warning';
	return 'ok';
}

export const stateTone: Record<SSLState, Tone> = {
	ok: 'ok',
	expiring: 'warning',
	expired: 'danger',
	invalid: 'danger',
	error: 'danger',
	pending: 'neutral'
};

/** A check the hub could not make: its error says nothing about the certificate (S2-SSL-6). */
export const hubSide = (x: SSLTarget) =>
	x.error === 'hub offline' || x.error === 'egress: hub addresses unknown';

/** Targets that need attention: the "Certificates" stat card and the SSL tab dot. */
export const needsAttention = (x: SSLTarget) =>
	x.enabled && (x.state === 'expiring' || x.state === 'expired' || x.state === 'invalid');

export type SslAction = 'details' | 'check' | 'edit' | 'delete';

/** Only a standalone target (not auto-created, no linked site) can be deleted (S2-API-14). */
export const canDelete = (x: SSLTarget) => !x.auto_created && x.sites.length === 0;
