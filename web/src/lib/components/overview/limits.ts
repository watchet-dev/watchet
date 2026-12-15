// Workspace quota usage for the overview: the limits of the dashboard summary (`workspace.limits`,
// keyed by the quota column) against what the workspace has. Backup storage is limited in GiB and
// used in bytes, so its row is in bytes.
import { GIB, GIB_QUOTA, QUOTAS, type Quota } from '#lib/components/common/quotas.js';

export type QuotaRow = {
	key: Quota;
	/** null while unknown. */
	used: number | null;
	limit: number;
	/** 0–100; a limit of 0 or one already passed reads as full. */
	pct: number | null;
	bytes: boolean;
};

/** Rows for the known quotas the workspace has, in display order; other keys of `limits` are skipped. */
export function quotaRows(
	limits: Record<string, number>,
	used: Partial<Record<string, number | null>>
): QuotaRow[] {
	return QUOTAS.filter((k) => k in limits).map((key) => {
		const bytes = key === GIB_QUOTA;
		const limit = bytes ? limits[key] * GIB : limits[key];
		const u = used[key] ?? null;
		const pct = u == null ? null : limit > 0 ? Math.min(100, (u / limit) * 100) : 100;
		return { key, used: u, limit, pct, bytes };
	});
}
