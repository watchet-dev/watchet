// Mute of a monitored object (a site, a server, an errors project): its incidents are recorded but
// not notified until `muted_until_ms`.

/** Whether the mute is still ahead of `now`. */
export const isMuted = (until: number | null, now = Date.now()) => until != null && until > now;

const H = 3_600_000;
/** The mute durations every mute menu offers (bulk and single). */
export const MUTE_OPTIONS = [
	{ key: '1h', ms: H },
	{ key: '8h', ms: 8 * H },
	{ key: '24h', ms: 24 * H },
	{ key: '7d', ms: 7 * 24 * H },
	// The hub accepts at most 365 days ahead (S2-VAL-6); an hour less leaves room for a client
	// clock that runs ahead of the hub's.
	{ key: '1y', ms: 365 * 24 * H - H }
];
