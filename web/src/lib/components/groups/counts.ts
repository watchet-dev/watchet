// The items of a group in the groups dialog, such as "2 sites, 1 server"; the types it holds none
// of are left out.
import type { GroupCounts } from '#lib/api/types/groups.js';
import { t, tn } from '#lib/i18n/index.svelte.js';

const kinds = ['sites', 'ssl', 'servers', 'heartbeats'] as const;

export function countsText(c: GroupCounts): string {
	const parts = kinds.filter((k) => c[k] > 0).map((k) => tn(`groups.count.${k}`, c[k]));
	return parts.length ? parts.join(', ') : t('groups.count.none');
}
