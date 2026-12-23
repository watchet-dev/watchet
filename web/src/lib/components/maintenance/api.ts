// Requests of the Maintenance page (docs/spec/impl/stage-20/00-maintenance-windows.md, "API").
import { api, ws } from '#lib/api/http.js';
import type {
	MaintenanceOverview,
	MaintenanceRun,
	MaintenanceWindow
} from '#lib/api/types/maintenance.js';
import type { WindowDraft } from './form.js';

export type StartDraft = Pick<
	WindowDraft,
	'name' | 'duration_min' | 'all' | 'items' | 'public_text'
>;

export const historyPath = (slug: string) => ws(slug, '/maintenance/history');

export const maintenanceActions = (slug: string) => {
	const path = (rest = '') => ws(slug, `/maintenance${rest}`);
	return {
		overview: (signal?: AbortSignal) => api.get<MaintenanceOverview>(path(), { signal }),
		/** `rid` stays the same while a form is open, so a repeated send makes one window (S20-API-3). */
		create: (draft: WindowDraft, rid: string) =>
			api.post<MaintenanceWindow>(path(), { ...draft, rid }),
		start: (draft: StartDraft, rid: string) =>
			api.post<MaintenanceWindow>(path('/start'), { ...draft, rid }),
		update: (id: string, draft: WindowDraft) => api.patch<MaintenanceWindow>(path(`/${id}`), draft),
		remove: (id: string) => api.del(path(`/${id}`)),
		end: (run: string) => api.post<MaintenanceRun>(path(`/runs/${run}/end`))
	};
};
