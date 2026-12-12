// Merges a fresh API response into the previous one in place, so a poll changes only the values that
// differ: with Svelte's deep $state proxies, only what reads a changed value updates, instead of the
// whole page reacting to a new object.

const isPlain = (v: unknown): v is Record<string, unknown> => {
	if (v === null || typeof v !== 'object' || Array.isArray(v)) return false;
	const proto: unknown = Object.getPrototypeOf(v);
	return proto === Object.prototype || proto === null;
};

/**
 * Returns `target` updated to equal `source` when both are plain objects or both arrays; otherwise
 * `source`. Unchanged nested objects keep their identity.
 */
export function reconcile<T>(target: unknown, source: T): T {
	if (Array.isArray(target) && Array.isArray(source)) {
		const t = target as unknown[];
		if (t.length > source.length) t.length = source.length;
		source.forEach((v: unknown, i) => {
			const next = reconcile(t[i], v);
			if (i >= t.length || t[i] !== next) t[i] = next;
		});
		return t as T;
	}
	if (isPlain(target) && isPlain(source)) {
		for (const k of Object.keys(target)) if (!(k in source)) delete target[k];
		for (const [k, v] of Object.entries(source)) {
			const next = reconcile(target[k], v);
			if (!(k in target) || target[k] !== next) target[k] = next;
		}
		return target as T;
	}
	return source;
}
