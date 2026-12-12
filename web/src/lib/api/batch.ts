// Batch reads keyed by id (sites/uptime, backups/runs): the hub takes at most 50 ids per request.

export const BATCH_IDS = 50;

/** Asks `fetch` for the ids in parts of at most 50, one after another, and merges the answers. */
export async function byIds<T>(
	ids: string[],
	fetch: (part: string[]) => Promise<Record<string, T>>
): Promise<Record<string, T>> {
	const out: Record<string, T> = {};
	for (let i = 0; i < ids.length; i += BATCH_IDS)
		Object.assign(out, await fetch(ids.slice(i, i + BATCH_IDS)));
	return out;
}
