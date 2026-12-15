// The hub's cached health (GET /health, S0 "Health"): the database write probe and every registered
// component. The route answers 503 with the same body while something fails, so it is read without
// the API module, which drops the body of a non-2xx answer.
import { API, ApiError } from '#lib/api/http.js';
import type { HubHealth } from '#lib/api/types/admin.js';

export type HealthRow = { name: string; ok: boolean; detail: string };

/** The database first, then failing components, then the rest, each group by name. */
export function healthRows(h: HubHealth): HealthRow[] {
	const parts = Object.entries(h.components)
		.map(([name, c]) => ({ name, ok: c.ok, detail: c.detail }))
		.sort((a, b) => Number(a.ok) - Number(b.ok) || a.name.localeCompare(b.name));
	return [{ name: 'database', ok: h.db_ok, detail: '' }, ...parts];
}

export async function readHealth(signal?: AbortSignal): Promise<HubHealth> {
	let res: Response;
	try {
		res = await fetch(`${API}/health`, { headers: { Accept: 'application/json' }, signal });
	} catch (e) {
		if (e instanceof DOMException && e.name === 'AbortError') throw e;
		throw new ApiError(0, 'network', 'Network error');
	}
	const body: unknown = await res.json().catch(() => null);
	if ((res.ok || res.status === 503) && body && typeof body === 'object' && 'components' in body)
		return body as HubHealth;
	throw new ApiError(res.status, 'internal', res.statusText);
}
