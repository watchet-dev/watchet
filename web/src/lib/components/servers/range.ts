// The chart window of the server page (S3-API-4): a preset that ends now or a fixed
// custom span, and the tier to read.
import type { Resolution, Series } from '#lib/api/types/servers.js';
import { fromLocalInput, userTz } from '#lib/utils/time.js';
import { RANGE_MS, type Range } from './metrics.js';

export type View = { range: Range | 'custom'; from: number; to: number; res: Resolution };

export const DEFAULT_VIEW: View = { range: '24h', from: 0, to: 0, res: 'auto' };
export const RESOLUTIONS: Resolution[] = ['auto', 'raw', '1m', '1h'];

/** The longest span the hub reads at once (S3-API-4). */
const MAX_SPAN_MS = 400 * 86_400_000;

export function bounds(v: View, now: number): { from: number; to: number } {
	if (v.range === 'custom') return { from: v.from, to: v.to };
	return { from: now - RANGE_MS[v.range], to: now };
}

/** Live mode: the 1 h preset on raw samples appends new points every 5 s. */
export const isLive = (v: View) => v.range === '1h' && (v.res === 'auto' || v.res === 'raw');

/** Disk history has no raw tier (S3-API-7). */
export const diskRes = (res: Resolution) => (res === 'raw' ? 'auto' : res);

/**
 * The next metrics read: in live mode after a raw read, only the raw points newer than the last one
 * (the caller appends them and drops points before `from`); else the whole window.
 */
export function metricsQuery(v: View, now: number, fields: string[], prev?: Series) {
	const { from, to } = bounds(v, now);
	const last = prev?.ts_ms.at(-1);
	const append = isLive(v) && prev?.res === 'raw' && last != null;
	const query = append
		? { from: last + 1, to, res: 'raw', fields: fields.join(',') }
		: { from, to, res: v.res, fields: fields.join(',') };
	return { append, from, query };
}

export type CustomError = 'invalid' | 'order' | 'span';

/** Two `datetime-local` values in the user's zone, the one the applied range is shown in, as a span the hub accepts. */
export function parseCustom(
	fromText: string,
	toText: string,
	/** The span the inputs were filled from. */
	was: { from: number; to: number } | null = null,
	tz = userTz()
): { from: number; to: number } | { error: CustomError } {
	const from = fromLocalInput(fromText, was?.from, tz);
	const to = fromLocalInput(toText, was?.to, tz);
	if (from == null || to == null) return { error: 'invalid' };
	if (to <= from) return { error: 'order' };
	if (to - from > MAX_SPAN_MS) return { error: 'span' };
	return { from, to };
}
