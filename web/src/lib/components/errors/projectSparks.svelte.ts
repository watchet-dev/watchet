// 24 h histograms of the "By project" list, loaded for all its projects at once (S4-API-16, S4-API-17).
import { api, ws } from '#lib/api/http.js';
import { byIds } from '#lib/api/batch.js';
import type { Histogram, Project } from '#lib/api/types/errors.js';

export class ProjectSparks {
	hist = $state<Record<string, Histogram>>({});
	/** The last load failed: a project without a histogram has none to wait for. */
	failed = $state(false);

	constructor(private slug: string) {}

	/** Never throws: the list works without its sparklines and keeps the ones it already has. */
	async load(projects: Pick<Project, 'id' | 'last_event_ms'>[], signal: AbortSignal) {
		const ids = projects.filter((p) => p.last_event_ms !== null).map((p) => p.id);
		try {
			this.hist = await byIds(ids, (part) =>
				api.get<Record<string, Histogram>>(ws(this.slug, '/errors/projects/histogram'), {
					query: { ids: part.join(',') },
					signal
				})
			);
			this.failed = false;
		} catch {
			if (!signal.aborted) this.failed = true;
		}
	}
}
