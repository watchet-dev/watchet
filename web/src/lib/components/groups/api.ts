// Requests of the groups screens (docs/spec/impl/stage-17/00-groups.md).
import { api, ws } from '#lib/api/http.js';
import type {
	BulkActionName,
	BulkKind,
	BulkResponse,
	BulkResult,
	Group
} from '#lib/api/types/groups.js';
import { runChunks } from './bulk.js';

export const listGroups = (slug: string, signal?: AbortSignal) =>
	api.get<{ items: Group[] }>(ws(slug, '/groups'), { signal }).then((r) => r.items);

export const createGroup = (slug: string, name: string) =>
	api.post<Group>(ws(slug, '/groups'), { name });

export const renameGroup = (slug: string, id: string, name: string) =>
	api.patch<Group>(ws(slug, `/groups/${id}`), { name });

export const deleteGroup = (slug: string, id: string) => api.del(ws(slug, `/groups/${id}`));

/** What an action adds to the ids: the target group of a move, the end of a mute. */
export type BulkArgs =
	| { action: 'move'; group_id: string | null }
	| { action: 'mute'; muted_until_ms: number }
	| { action: Exclude<BulkActionName, 'move' | 'mute'> };

export const sendBulk = (slug: string, kind: BulkKind, ids: string[], args: BulkArgs) =>
	runChunks(ids, (part) =>
		api
			.post<BulkResponse>(ws(slug, `/${kind}/bulk`), { ...args, ids: part })
			.then((r): BulkResult[] => r.results)
	);
