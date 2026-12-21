// Stage 17 group types: docs/spec/impl/stage-17/00-groups.md. Times are unix ms.

export type GroupCounts = { sites: number; ssl: number; servers: number; heartbeats: number };

export type Group = {
	id: string;
	name: string;
	created: number;
	updated: number;
	counts: GroupCounts;
};

/** The four lists that have groups; also the path of their bulk route. */
export type BulkKind = 'sites' | 'ssl' | 'servers' | 'heartbeats';
export type BulkActionName = 'move' | 'pause' | 'resume' | 'mute' | 'unmute' | 'delete';

/** Body of `POST /{kind}/bulk` (at most 100 ids). */
export type BulkRequest = {
	action: BulkActionName;
	ids: string[];
	/** Only for `move`, where it is required; null leaves the items without a group. */
	group_id?: string | null;
	/** Only for `mute`, where it is required. */
	muted_until_ms?: number;
};

export type BulkItemError = { code: string; message: string };
export type BulkResult = { id: string; ok: boolean; error?: BulkItemError };
export type BulkResponse = { results: BulkResult[] };
