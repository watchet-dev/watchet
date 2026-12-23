// Requests of uptime reports (docs/spec/impl/stage-21/00-status-pages.md, "Reports").
import { api, ws } from '#lib/api/http.js';
import type { ReportSchedule, SlaReport } from '#lib/api/types/reports.js';

export type ScheduleDraft = Omit<ReportSchedule, 'id' | 'next_ms' | 'created' | 'updated'>;

export type ReportQuery = {
	from: string;
	to: string;
	time_zone: string;
	group?: string;
	sites?: string[];
};

/** The query of a report; `format` picks the page's data or the CSV file. */
export const slaPath = (slug: string, query: ReportQuery, format: '' | '.csv' = '') => {
	const params = new URLSearchParams({
		from: query.from,
		to: query.to,
		time_zone: query.time_zone
	});
	if (query.group) params.set('group', query.group);
	else if (query.sites?.length) params.set('sites', query.sites.join(','));
	return `${ws(slug, `/reports/sla${format}`)}?${params}`;
};

export const reportActions = (slug: string) => {
	const path = (rest = '') => ws(slug, `/report-schedules${rest}`);
	return {
		sla: (query: ReportQuery, signal?: AbortSignal) =>
			api.get<SlaReport>(slaPath(slug, query), { signal }),
		schedules: (signal?: AbortSignal) => api.get<{ items: ReportSchedule[] }>(path(), { signal }),
		/** `rid` stays the same while a form is open, so a repeated send makes one schedule. */
		create: (draft: ScheduleDraft, rid: string) =>
			api.post<ReportSchedule>(path(), { ...draft, rid }),
		update: (id: string, draft: ScheduleDraft) => api.patch<ReportSchedule>(path(`/${id}`), draft),
		remove: (id: string) => api.del(path(`/${id}`)),
		send: (id: string, rid: string) => api.post(path(`/${id}/send`), { rid })
	};
};
