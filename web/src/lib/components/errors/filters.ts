// Issue table filters kept in the URL, so a reload, the back button or a shared link shows the same
// list. Parameter names match the GET errors/issues query (S4-API-8,
// S24-REL-5).
import { LEVELS } from '#lib/api/types/errors.js';
import type { IssueFilters } from './logic.js';

const STATUSES = ['unresolved', 'resolved', 'ignored', 'all'] as const;
const KEYS = ['project', 'level', 'environment', 'release', 'q'] as const;

/** Filters from the query string; unknown statuses and levels are dropped, as the hub rejects them. */
export function filtersFromQuery(q: Pick<URLSearchParams, 'get'>): IssueFilters {
	const level = q.get('level');
	return {
		status: STATUSES.find((s) => s === q.get('status')) ?? 'unresolved',
		project: q.get('project') || undefined,
		level: LEVELS.find((l) => l === level),
		environment: q.get('environment') || undefined,
		release: q.get('release') || undefined,
		q: q.get('q') || undefined
	};
}

/** `url` with the filters written over it; the default status and empty values are left out. */
export function filtersUrl(url: Pick<URL, 'href'>, f: IssueFilters): URL {
	const out = new URL(url.href);
	const p = out.searchParams;
	if (f.status === 'unresolved') p.delete('status');
	else p.set('status', f.status);
	for (const k of KEYS) {
		// The hub compares a release exactly, spaces included.
		const v = k === 'release' ? f[k] : f[k]?.trim();
		if (v) p.set(k, v);
		else p.delete(k);
	}
	return out;
}
