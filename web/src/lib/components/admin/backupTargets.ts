// Hub admin's view of pending storage target changes (S14-API-5).
import { api } from '#lib/api/http.js';
import type { PendingTarget } from '#lib/api/types/admin.js';

const enc = encodeURIComponent;

export const listPendingTargets = (signal?: AbortSignal) =>
	api.get<PendingTarget[]>('/hub/backups/targets', { signal });

/** `token` is the confirm token of action `backup.target_approve` for this change. */
export const approveTarget = (id: string, token: string) =>
	api.post<PendingTarget>(`/hub/backups/targets/${enc(id)}/approve`, {}, { confirm: token });

export const cancelPendingTarget = (id: string) =>
	api.post<PendingTarget>(`/hub/backups/targets/${enc(id)}/cancel`, {});
