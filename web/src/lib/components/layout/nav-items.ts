// Which nav items the sidebar shows and where they point (stage-0 spec, "Nav registry").
import { ws } from '#lib/api/http.js';
import type { Role } from '#lib/api/types/core.js';
import type { NavItem } from '#lib/nav.js';

const rank: Record<Role, number> = { observer: 0, developer: 1, owner: 2 };

export type ShownItem = NavItem & { to: string; exact: boolean; alsoTo: string[] };

/**
 * Workspace items need a workspace; items above the caller's role are hidden (the hub enforces it
 * anyway); admin items only for hub admins. A hub admin who is not a member (role null) sees the
 * items without `minRole`.
 */
export function shownNav(
	items: NavItem[],
	ctx: { slug: string | null; role: Role | null; isAdmin: boolean }
): ShownItem[] {
	return items
		.filter((it) => {
			if (it.scope === 'admin') return ctx.isAdmin;
			if (!ctx.slug) return false;
			if (!it.minRole) return true;
			return ctx.role !== null && rank[ctx.role] >= rank[it.minRole];
		})
		.sort((a, b) => a.order - b.order)
		.map((it) => ({
			...it,
			to: it.scope === 'admin' ? it.href : ws(ctx.slug ?? '', it.href),
			exact: it.scope === 'workspace' && it.href === '',
			alsoTo: (it.also ?? []).map((p) => ws(ctx.slug ?? '', p))
		}));
}

/** Admin items cover the whole /admin section, whatever page their href opens. */
export function isActive(pathname: string, item: ShownItem): boolean {
	if (item.exact) return pathname === item.to || pathname === item.to + '/';
	const base = item.scope === 'admin' ? '/admin' : item.to;
	return [base, ...item.alsoTo].some((b) => pathname === b || pathname.startsWith(b + '/'));
}

/** "Ada Lovelace" → "DB"; falls back to the e-mail's first letter. */
export function initials(name: string, email: string): string {
	const parts = name.trim().split(/\s+/).filter(Boolean);
	const s =
		parts.length > 1 ? parts[0][0] + parts[parts.length - 1][0] : (parts[0] ?? email).slice(0, 2);
	return s.toUpperCase();
}
