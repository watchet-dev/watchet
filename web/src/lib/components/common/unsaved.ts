// Whether a form holds unsaved input: a field differs from the value the form opened with
// (docs/design/app.md "Dialogs"). Text is compared without surrounding spaces, and an erased field
// equals the empty value it opened with: undefined, null and '' are the same.

const isEmpty = (v: unknown) => v == null || (typeof v === 'string' && v.trim() === '');

const isRecord = (v: unknown): v is Record<string, unknown> =>
	typeof v === 'object' && v !== null && !Array.isArray(v);

export function changed(initial: unknown, current: unknown): boolean {
	if (isEmpty(initial) || isEmpty(current)) return isEmpty(initial) !== isEmpty(current);
	if (typeof initial === 'string' && typeof current === 'string')
		return initial.trim() !== current.trim();
	if (Array.isArray(initial) && Array.isArray(current))
		return initial.length !== current.length || initial.some((v, i) => changed(v, current[i]));
	if (isRecord(initial) && isRecord(current)) {
		const keys = new Set([...Object.keys(initial), ...Object.keys(current)]);
		return [...keys].some((k) => changed(initial[k], current[k]));
	}
	return !Object.is(initial, current);
}
