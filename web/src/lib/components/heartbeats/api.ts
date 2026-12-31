// Requests of the Heartbeats screens (docs/spec/impl/stage-10/00-heartbeats.md, "Workspace API").
import { all, api, ws } from '#lib/api/http.js';
import type { Heartbeat, HeartbeatDraft } from '#lib/api/types/heartbeats.js';

/** Every heartbeat, in pages of 50 (`all`), sorted by name. */
export const listHeartbeats = (slug: string, signal?: AbortSignal) =>
	all<Heartbeat>(ws(slug, '/heartbeats'), {}, signal);

/** What the detail page's header buttons ask for. */
export type HeartbeatAction = 'pause' | 'resume' | 'edit' | 'delete';

export const pingsPath = (slug: string, id: string) => ws(slug, `/heartbeats/${id}/pings`);

export const heartbeatActions = (slug: string) => {
	const path = (id: string, rest = '') => ws(slug, `/heartbeats/${id}${rest}`);
	return {
		get: (id: string, signal?: AbortSignal) => api.get<Heartbeat>(path(id), { signal }),
		/** `rid` stays the same while a form is open, so a repeated send makes one heartbeat (S0-HTTP-20). */
		create: (draft: HeartbeatDraft, rid: string) =>
			api.post<Heartbeat>(ws(slug, '/heartbeats'), { ...draft, rid }),
		update: (id: string, draft: HeartbeatDraft) => api.patch<Heartbeat>(path(id), draft),
		pause: (id: string) => api.post<Heartbeat>(path(id, '/pause')),
		resume: (id: string) => api.post<Heartbeat>(path(id, '/resume')),
		mute: (id: string, until: number | null) =>
			api.patch<Heartbeat>(path(id), { muted_until_ms: until }),
		/** Needs a confirm token for action `heartbeat.regenerate`, target the heartbeat id. */
		regenerate: (id: string, token: string) =>
			api.post<Heartbeat>(path(id, '/regenerate'), undefined, { confirm: token }),
		remove: (id: string) => api.del(path(id))
	};
};
