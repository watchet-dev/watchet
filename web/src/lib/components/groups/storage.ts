// Collapsed sections are remembered per browser, per workspace and list (S17-UI-1).
type Store = Pick<Storage, 'getItem' | 'setItem'>;

export const collapseKey = (slug: string, list: string) => `wt_groups:${slug}:${list}`;

export function loadCollapsed(store: Store, slug: string, list: string): Set<string> {
	try {
		const v: unknown = JSON.parse(store.getItem(collapseKey(slug, list)) ?? '[]');
		return new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []);
	} catch {
		return new Set();
	}
}

export function saveCollapsed(store: Store, slug: string, list: string, set: ReadonlySet<string>) {
	try {
		store.setItem(collapseKey(slug, list), JSON.stringify([...set]));
	} catch {
		/* private mode */
	}
}
