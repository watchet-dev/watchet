// Selection of list rows (S17-UI-3) as immutable sets of ids, so a `$state` holding one updates
// by being replaced.
export type BoxState = 'none' | 'some' | 'all';

/** The state of a section or list box over the ids it covers. */
export function boxState(sel: ReadonlySet<string>, ids: readonly string[]): BoxState {
	let n = 0;
	for (const id of ids) if (sel.has(id)) n++;
	return n === 0 ? 'none' : n === ids.length ? 'all' : 'some';
}

export function setMany(sel: ReadonlySet<string>, ids: readonly string[], on: boolean) {
	const out = new Set(sel);
	for (const id of ids) {
		if (on) out.add(id);
		else out.delete(id);
	}
	return out;
}

/** A new empty set; a component keeps its selection in one and replaces it, never mutates it. */
export const emptyIds = (): Set<string> => new Set();

export const toggleOne = (sel: ReadonlySet<string>, id: string) => setMany(sel, [id], !sel.has(id));

/** Keeps the ids that are still there; the same set when nothing was dropped. */
export function prune(sel: Set<string>, present: Iterable<string>): Set<string> {
	const here = new Set(present);
	const kept = [...sel].filter((id) => here.has(id));
	return kept.length === sel.size ? sel : new Set(kept);
}

/** What a row needs to show and flip its checkbox. */
export type SelectCtx = { has: (id: string) => boolean; toggle: (id: string) => void };
