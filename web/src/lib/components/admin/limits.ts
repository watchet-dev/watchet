// Workspace limits form (stage-1 03-api.md, S1-API-8): the registered quotas as string drafts, the
// values the hub accepts (whole numbers from 0 to the quota's highest), and a PATCH body with only what changed.
import type { Workspace, WorkspaceLimits } from '#lib/api/types/admin.js';
import { QUOTAS, isQuota } from '#lib/components/common/quotas.js';

/** The highest value the hub accepts: 1000, for status pages 10 (S21-PG-2). */
export const limitMax = (name: string) => (name === 'status_pages' ? 10 : 1000);

export type LimitsDraft = {
	limits: Record<string, string>;
	allow_private_targets: boolean;
	allow_hub_storage: boolean;
};

export type LimitsPatch = {
	limits?: Record<string, number>;
	allow_private_targets?: boolean;
	allow_hub_storage?: boolean;
};

/** The workspace's quotas: the known ones in display order, then any the UI does not know, sorted. */
export function limitNames(l: WorkspaceLimits): string[] {
	const names = Object.keys(l.limits);
	return [...QUOTAS.filter((n) => names.includes(n)), ...names.filter((n) => !isQuota(n)).sort()];
}

export const draftOfLimits = (l: WorkspaceLimits): LimitsDraft => ({
	limits: Object.fromEntries(Object.entries(l.limits).map(([k, v]) => [k, String(v)])),
	allow_private_targets: l.allow_private_targets,
	allow_hub_storage: l.allow_hub_storage
});

const valueOf = (name: string, s: string): number | null => {
	const v = s.trim() === '' ? Number.NaN : Number(s);
	return Number.isInteger(v) && v >= 0 && v <= limitMax(name) ? v : null;
};

/** Names whose value the hub would refuse, sorted. */
export function invalidLimits(d: LimitsDraft): string[] {
	return Object.keys(d.limits)
		.filter((k) => valueOf(k, d.limits[k]) === null)
		.sort();
}

/**
 * Workspaces whose private-targets flag the admin list still has to read: the list route does not
 * carry it, so each live workspace's limits are read once. Deleted ones show none.
 */
export const unknownPrivate = (
	items: Pick<Workspace, 'id' | 'status'>[],
	known: Record<string, boolean>
) => items.filter((w) => w.status !== 'deleted' && !(w.id in known)).map((w) => w.id);

export function limitsPatch(l: WorkspaceLimits, d: LimitsDraft): LimitsPatch {
	const body: LimitsPatch = {};
	const changed: Record<string, number> = {};
	for (const [k, s] of Object.entries(d.limits)) {
		const v = valueOf(k, s);
		if (v !== null && v !== l.limits[k]) changed[k] = v;
	}
	if (Object.keys(changed).length) body.limits = changed;
	if (d.allow_private_targets !== l.allow_private_targets)
		body.allow_private_targets = d.allow_private_targets;
	if (d.allow_hub_storage !== l.allow_hub_storage) body.allow_hub_storage = d.allow_hub_storage;
	return body;
}
