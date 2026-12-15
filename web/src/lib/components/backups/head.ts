// The first page of a newest-first list, read again while older pages stay loaded below it.

export type Merged<T> = { items: T[]; joined: boolean };

/**
 * Puts a freshly read first page on top of the loaded list. When the page's last item is in the
 * list, the items after it stay (`joined`); otherwise the page does not reach the loaded ones, or
 * nothing was loaded, and the list starts over from the page.
 */
export function mergeHead<T>(loaded: T[], fresh: T[], key: (x: T) => string | number): Merged<T> {
	const last = fresh.at(-1);
	const at = last === undefined ? -1 : loaded.findIndex((x) => key(x) === key(last));
	if (at < 0) return { items: fresh, joined: false };
	return { items: [...fresh, ...loaded.slice(at + 1)], joined: true };
}
