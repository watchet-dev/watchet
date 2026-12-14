// Requests of the Sites screens (docs/spec/impl/stage-2/03-api.md, routes 89–101 and 154).
import { api, ws, type Page } from '#lib/api/http.js';
import { byIds } from '#lib/api/batch.js';
import type { CheckResult, Site, SiteItem, Sparklines, UptimeDay } from '#lib/api/types/sites.js';
import type { SSLTarget } from '#lib/api/types/ssl.js';

/** Every site, in pages of 100 (the route's maximum, S2-API-1). */
export async function listSites(slug: string, sort: 'name' | 'status', signal?: AbortSignal) {
	const out: SiteItem[] = [];
	let cursor: string | null = null;
	do {
		const p: Page<SiteItem> = await api.get<Page<SiteItem>>(ws(slug, '/sites'), {
			query: { sort, limit: 100, cursor },
			signal
		});
		out.push(...p.items);
		cursor = p.next_cursor;
	} while (cursor);
	return out;
}

/** Hourly latency of the last `hours` (1–168) for the given sites, at most 100 ids per request (S2-API-10). */
export async function sparklines(slug: string, ids: string[], hours: number, signal?: AbortSignal) {
	const out: Sparklines = {};
	for (let i = 0; i < ids.length; i += 100) {
		const part = await api.get<Sparklines>(ws(slug, '/sites/sparklines'), {
			query: { ids: ids.slice(i, i + 100).join(','), hours },
			signal
		});
		Object.assign(out, part);
	}
	return out;
}

/** Every SSL target (Stage 0 paging, 200 per page). */
export async function listSsl(slug: string, signal?: AbortSignal) {
	const out: SSLTarget[] = [];
	let cursor: string | null = null;
	do {
		const p: Page<SSLTarget> = await api.get<Page<SSLTarget>>(ws(slug, '/ssl'), {
			query: { limit: 200, cursor },
			signal
		});
		out.push(...p.items);
		cursor = p.next_cursor;
	} while (cursor);
	return out;
}

export const siteActions = (slug: string) => ({
	checkNow: (id: string) => api.post<CheckResult>(ws(slug, `/sites/${id}/check-now`)),
	pause: (id: string) => api.post<Site>(ws(slug, `/sites/${id}/pause`)),
	resume: (id: string) => api.post<Site>(ws(slug, `/sites/${id}/resume`)),
	mute: (id: string, until: number | null) =>
		api.patch<Site>(ws(slug, `/sites/${id}`), { muted_until_ms: until }),
	remove: (id: string) => api.del(ws(slug, `/sites/${id}`))
});

/** Daily uptime of the last `days` (1–90) per site for the list's bars, 50 sites per request (S2-API-19). */
export const uptimeDays = (slug: string, ids: string[], days: number, signal?: AbortSignal) =>
	byIds(ids, (part) =>
		api.get<Record<string, UptimeDay[]>>(ws(slug, '/sites/uptime'), {
			query: { ids: part.join(','), days },
			signal
		})
	);
