// What an issue's status means right now (resolved when and for which release, how long an ignore
// lasts, the last regression), and the body of a custom ignore.
import type { Issue, IssuePatch } from '#lib/api/types/errors.js';

export type StateNote =
	| { kind: 'resolved'; at: number | null; release: string | null }
	/** `until` and `left` both null: ignored until someone changes it. */
	| { kind: 'ignored'; until: number | null; left: number | null }
	| { kind: 'regressed'; at: number };

export function issueNotes(i: Issue): StateNote[] {
	const out: StateNote[] = [];
	if (i.status === 'resolved')
		out.push({ kind: 'resolved', at: i.resolved_ms, release: i.resolved_in_release });
	if (i.status === 'ignored')
		out.push({
			kind: 'ignored',
			until: i.ignored_until_ms,
			// The hub stores the event count that reopens the issue, not the events still to come.
			left: i.ignore_until_count == null ? null : Math.max(0, i.ignore_until_count - i.event_count)
		});
	if (i.regressed_ms) out.push({ kind: 'regressed', at: i.regressed_ms });
	return out;
}

export type IgnoreUnit = 'h' | 'd';
/** An empty number field reads as null or undefined. */
export type IgnoreInput = {
	duration: number | null | undefined;
	unit: IgnoreUnit;
	count: number | null | undefined;
};

/** Hub limits of a custom ignore (S4-VAL-4): 60 s to 30 days, 1 to 1,000,000 events. */
export const IGNORE_MAX = { h: 720, d: 30, count: 1_000_000 } as const;
const UNIT_S: Record<IgnoreUnit, number> = { h: 3600, d: 86400 };

const whole = (n: number, max: number) => Number.isInteger(n) && n >= 1 && n <= max;

/** The PATCH body of a custom ignore, or null while the form is empty or out of limits. */
export function ignoreBody(x: IgnoreInput): IssuePatch | null {
	if (x.duration == null && x.count == null) return null;
	if (x.duration != null && !whole(x.duration, IGNORE_MAX[x.unit])) return null;
	if (x.count != null && !whole(x.count, IGNORE_MAX.count)) return null;
	const body: IssuePatch = { status: 'ignored' };
	if (x.duration != null) body.ignore_for_s = x.duration * UNIT_S[x.unit];
	if (x.count != null) body.ignore_count = x.count;
	return body;
}
