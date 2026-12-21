// Merges a fresh API response into the previous one in place, so a poll changes only the values that
// differ: with Svelte's deep $state proxies, only what reads a changed value updates, instead of the
// whole page reacting to a new object.
//
// Pages hold on to polled objects, such as the one a delete dialog was opened for. So an object is
// only ever updated with newer data of itself, told by its id, and never becomes another one.

const isPlain = (v: unknown): v is Record<string, unknown> => {
	if (v === null || typeof v !== 'object' || Array.isArray(v)) return false;
	const proto: unknown = Object.getPrototypeOf(v);
	return proto === Object.prototype || proto === null;
};

/** The id of an API object; a workspace member has only its user's. */
const idOf = (v: unknown): unknown => {
	if (!isPlain(v)) return undefined;
	return v.id ?? (isPlain(v.user) ? v.user.id : undefined);
};

function reconcileArray(target: unknown[], source: unknown[]) {
	const known = new Map<unknown, unknown>();
	for (const v of target) if (idOf(v) !== undefined) known.set(idOf(v), v);
	if (target.length > source.length) target.length = source.length;
	source.forEach((v, i) => {
		const id = idOf(v);
		// Objects without an id, such as containers, are replaced: nothing tells which one it is.
		const previous = isPlain(v) ? known.get(id) : target[i];
		known.delete(id);
		const next = reconcile(previous, v);
		if (i >= target.length || target[i] !== next) target[i] = next;
	});
}

/**
 * Returns `target` updated to equal `source` when both are the same object (no id, or the same one)
 * or both arrays; otherwise `source`. Unchanged nested objects keep their identity, and objects of a
 * list keep it when they move.
 */
export function reconcile<T>(target: unknown, source: T): T {
	if (Array.isArray(target) && Array.isArray(source)) {
		reconcileArray(target, source);
		return target as T;
	}
	if (isPlain(target) && isPlain(source) && idOf(target) === idOf(source)) {
		for (const k of Object.keys(target)) if (!(k in source)) delete target[k];
		for (const [k, v] of Object.entries(source)) {
			const next = reconcile(target[k], v);
			if (!(k in target) || target[k] !== next) target[k] = next;
		}
		return target as T;
	}
	return source;
}
