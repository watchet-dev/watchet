// Sections of a list by group (S17-UI-1) and the `?group=` filter. The lists are loaded whole, so
// the grouping and the filter happen here.
import type { Group } from '#lib/api/types/groups.js';

/** 'all', 'none' (items without a group) or a group id. */
export type GroupFilter = string;

export type Section<T> = {
	/** The group id, or 'none' for the items without one. */
	key: string;
	group: Group | null;
	items: T[];
};

/** An id the workspace does not have, or a filter without groups, reads as 'all'. */
export function parseGroupFilter(param: string | null, groups: Group[]): GroupFilter {
	if (!param) return 'all';
	if (param === 'none') return groups.length ? 'none' : 'all';
	return groups.some((g) => g.id === param) ? param : 'all';
}

/** The `?group=` value; null drops the parameter. */
export const groupParam = (f: GroupFilter): string | null => (f === 'all' ? null : f);

/** `href` with `?group=` set to the filter, or dropped for 'all'; every other parameter stays. */
export function withGroupParam(href: string, f: GroupFilter): string {
	const u = new URL(href);
	const p = groupParam(f);
	if (p) u.searchParams.set('group', p);
	else u.searchParams.delete('group');
	return u.toString();
}

const byName = (a: Group, b: Group) =>
	a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }) || a.id.localeCompare(b.id);

/** A copy of the groups by name, case-insensitive (menus and selects). */
export const sortGroups = (groups: Group[]): Group[] => [...groups].sort(byName);

/**
 * Sections by name (case-insensitive), the items without a group last, empty ones left out. Without
 * groups there is one plain section, so the list looks as before.
 */
export function buildSections<T extends { group_id: string | null }>(
	items: T[],
	groups: Group[],
	filter: GroupFilter
): Section<T>[] {
	if (groups.length === 0) return items.length ? [{ key: 'none', group: null, items }] : [];
	const known = new Map(groups.map((g) => [g.id, g]));
	const buckets = new Map<string, T[]>();
	for (const it of items) {
		const key = it.group_id && known.has(it.group_id) ? it.group_id : 'none';
		if (filter !== 'all' && filter !== key) continue;
		const b = buckets.get(key);
		if (b) b.push(it);
		else buckets.set(key, [it]);
	}
	const out: Section<T>[] = sortGroups(groups)
		.filter((g) => buckets.has(g.id))
		.map((g) => ({ key: g.id, group: g, items: buckets.get(g.id) ?? [] }));
	const none = buckets.get('none');
	if (none) out.push({ key: 'none', group: null, items: none });
	return out;
}

/**
 * The items the list's box covers: those of the expanded sections, so a collapsed group is never
 * selected unseen. Without groups the list has no sections to collapse, and every item counts.
 */
export function openItems<T>(
	sections: Section<T>[],
	collapsed: ReadonlySet<string>,
	grouped: boolean
): T[] {
	return sections.filter((s) => !grouped || !collapsed.has(s.key)).flatMap((s) => s.items);
}
