// Requests of status pages and incident messages (docs/spec/impl/stage-21/00-status-pages.md).
import { api, ws } from '#lib/api/http.js';
import type { IncidentMessage, StatusOverview, StatusPage } from '#lib/api/types/status.js';

export type PageDraft = Omit<StatusPage, 'id' | 'code' | 'created' | 'updated'>;
type Messages = { items: IncidentMessage[] };

export const statusActions = (slug: string) => {
	const path = (rest = '') => ws(slug, `/status-pages${rest}`);
	const messages = (incident: string, rest = '') =>
		ws(slug, `/incidents/${incident}/messages${rest}`);
	return {
		overview: (signal?: AbortSignal) => api.get<StatusOverview>(path(), { signal }),
		/** `rid` stays the same while a form is open, so a repeated send makes one page. */
		create: (draft: PageDraft, rid: string) => api.post<StatusPage>(path(), { ...draft, rid }),
		update: (id: string, draft: PageDraft) => api.patch<StatusPage>(path(`/${id}`), draft),
		remove: (id: string) => api.del(path(`/${id}`)),
		messages: (incident: string, signal?: AbortSignal) =>
			api.get<Messages>(messages(incident), { signal }),
		addMessage: (incident: string, text: string, rid: string) =>
			api.post<Messages>(messages(incident), { text, rid }),
		removeMessage: (incident: string, id: string) => api.del(messages(incident, `/${id}`))
	};
};
