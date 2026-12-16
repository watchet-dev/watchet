// Filtering of the Sites list. The list is small (quota 20 by default), so it is loaded whole
// and filtered here; counts per status come from the same load.
import type { SiteItem, SiteStatus } from '#lib/api/types/sites.js';

export type SiteAction = 'check' | 'pause' | 'resume' | 'edit' | 'delete';
export type StatusFilter = SiteStatus | 'all';
export const FILTERS: StatusFilter[] = ['all', 'down', 'degraded', 'up', 'paused', 'unknown'];

export const isFilter = (v: string | null): v is StatusFilter =>
	v != null && (FILTERS as string[]).includes(v);

/**
 * S2-API-1 semantics: status equals, `q` a case-insensitive substring of name, URL or host
 * (S11-API-2); the list also matches tags, which the API's `q` does not search.
 */
export function filterSites(items: SiteItem[], status: StatusFilter, q: string): SiteItem[] {
	const needle = q.trim().toLowerCase();
	const hit = (v: string) => v.toLowerCase().includes(needle);
	return items.filter(
		(s) =>
			(status === 'all' || s.status === status) &&
			(!needle || hit(s.name) || hit(s.url) || hit(s.host) || s.tags.some(hit))
	);
}

export function countByStatus(items: SiteItem[]): Record<StatusFilter, number> {
	const c: Record<StatusFilter, number> = {
		all: items.length,
		down: 0,
		degraded: 0,
		up: 0,
		paused: 0,
		unknown: 0
	};
	for (const s of items) c[s.status]++;
	return c;
}
