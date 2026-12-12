// The +/- buttons of a number input: one step from the current value, rounded to the step's
// decimals (0.1 + 0.2 stays 0.3) and kept within [min, max]. An empty field starts at min, or
// one step from 0 when there is no min.

function decimals(n: number): number {
	const s = String(n);
	const dot = s.indexOf('.');
	return dot < 0 ? 0 : s.length - dot - 1;
}

export function stepValue(
	value: number | null | undefined,
	dir: 1 | -1,
	step: number,
	min?: number,
	max?: number
): number {
	const empty = value == null || Number.isNaN(value);
	let next = empty ? (min ?? dir * step) : value + dir * step;
	const places = Math.max(decimals(step), empty ? 0 : decimals(value));
	next = Number(next.toFixed(places));
	if (min != null && next < min) next = min;
	if (max != null && next > max) next = max;
	return next;
}

/** A number field bound to a string draft: '' is empty, anything else is its number. */
export function numOfDraft(s: string): number | null {
	const v = s.trim() === '' ? Number.NaN : Number(s);
	return Number.isNaN(v) ? null : v;
}

/** The string draft of a number field's value: empty when the field is empty. */
export function draftOfNum(v: number | null | undefined): string {
	return v == null || Number.isNaN(v) ? '' : String(v);
}
