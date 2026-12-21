// Bulk requests of a list (S17-UI-3): ids go in parts of at most 100, one after another, and the
// results are merged in the order of the ids.
import { ApiError } from '#lib/api/http.js';
import type { BulkResult } from '#lib/api/types/groups.js';

export const BULK_MAX = 100;

export function chunk<T>(a: readonly T[], size = BULK_MAX): T[][] {
	const out: T[][] = [];
	for (let i = 0; i < a.length; i += size) out.push(a.slice(i, i + size));
	return out;
}

/**
 * A part the hub refuses as a whole (rate limit, network) marks its ids and every later one failed
 * with that error, and keeps what the earlier parts did.
 */
export async function runChunks(
	ids: readonly string[],
	send: (part: string[]) => Promise<BulkResult[]>
): Promise<BulkResult[]> {
	const out: BulkResult[] = [];
	for (const part of chunk(ids)) {
		try {
			out.push(...(await send(part)));
		} catch (e) {
			const error =
				e instanceof ApiError
					? { code: e.code, message: e.message }
					: { code: 'internal', message: '' };
			const rest = ids.slice(out.length);
			out.push(...rest.map((id) => ({ id, ok: false, error })));
			break;
		}
	}
	return out;
}

export type Summary = { ok: number; failed: { id: string; code: string; message: string }[] };

export function summarize(results: readonly BulkResult[]): Summary {
	const failed: Summary['failed'] = [];
	let ok = 0;
	for (const r of results) {
		if (r.ok) ok++;
		else
			failed.push({ id: r.id, code: r.error?.code ?? 'internal', message: r.error?.message ?? '' });
	}
	return { ok, failed };
}
