// How a user arranged the sidebar (S0-NAV-1…5): the order of the sections and the ones put under "More".
// The functions take the whole registry, so a section the caller cannot see keeps its place.
import type { NavLayout } from '#lib/api/types/core.js';
import type { NavItem } from '#lib/nav.js';

type Section = Pick<NavItem, 'id' | 'order'>;

export const STANDARD: NavLayout = { order: [], hidden: [] };

/** Notifications, settings and admin are a group of their own at the end. */
export const isSecondary = (it: { order: number }) => it.order >= 80;

/** The overview is where a workspace opens, so it stays in sight. */
export const canHide = (id: string) => id !== 'overview';

export const isHidden = (layout: NavLayout, id: string) =>
	canHide(id) && layout.hidden.includes(id);

export const isStandard = (layout: NavLayout) => !layout.order.length && !layout.hidden.length;

/** The sections in the user's order; one the layout does not name follows its standard neighbour. */
export function arrange<T extends Section>(items: T[], layout: NavLayout): T[] {
	const standard = [...items].sort((a, b) => a.order - b.order);
	const rank = new Map(layout.order.map((id, i) => [id, i]));
	return [false, true].flatMap((secondary) => {
		const group = standard.filter((it) => isSecondary(it) === secondary);
		const out = group
			.filter((it) => rank.has(it.id))
			.sort((a, b) => (rank.get(a.id) ?? 0) - (rank.get(b.id) ?? 0));
		group.forEach((it, i) => {
			if (!rank.has(it.id)) out.splice(i === 0 ? 0 : out.indexOf(group[i - 1]) + 1, 0, it);
		});
		return out;
	});
}

export function withHidden(layout: NavLayout, id: string, hidden: boolean): NavLayout {
	const rest = layout.hidden.filter((x) => x !== id);
	return { ...layout, hidden: hidden && canHide(id) ? [...rest, id] : rest };
}

export type Place = {
	hidden: boolean;
	/** The rows of the section's group on screen in that part of the menu, without the section itself. */
	peers: string[];
	index: number;
};

/** The layout with a section put at its new place among its peers. */
export function moved(
	items: Section[],
	layout: NavLayout,
	id: string,
	{ hidden, peers, index }: Place
): NavLayout {
	let order = arrange(items, layout).map((it) => it.id);
	if (peers.length) {
		order = order.filter((x) => x !== id);
		const before = index < peers.length;
		const at = before ? order.indexOf(peers[index]) : order.indexOf(peers[peers.length - 1]) + 1;
		order.splice(at, 0, id);
	}
	// The standard order is stored as none, so sections of later versions come at their standard places.
	const standard = arrange(items, STANDARD).every((it, i) => it.id === order[i]);
	return { order: standard ? [] : order, hidden: withHidden(layout, id, hidden).hidden };
}

/** Key of the "Hidden" heading among the lines of the editor. */
export const HIDDEN_LINE = '#hidden';

/**
 * Where a dragged row lands: `top` is its place over the lines of the editor, whose peers of the same group are
 * `shown` and `hidden` (null: it cannot be hidden). A line gives way once the row is over half of it.
 */
export function dropAt(
	lines: { key: string; height: number }[],
	key: string,
	top: number,
	{ shown, hidden }: { shown: string[]; hidden: string[] | null }
): { hidden: boolean; index: number } {
	const middle = new Map<string, number>();
	let y = 0;
	for (const line of lines) {
		if (line.key === key) continue;
		middle.set(line.key, y + line.height / 2);
		y += line.height;
	}
	const passed = (k: string) => (middle.get(k) ?? 0) < top;
	const away = hidden !== null && passed(HIDDEN_LINE);
	return { hidden: away, index: (away ? hidden : shown).filter(passed).length };
}
