// The workspace's groups for a list (polled every 30 s) and the `?group=` filter in the URL
// (S17-UI-1). Call it while a component initialises.
import { goto } from '$app/navigation';
import { page } from '$app/state';
import { poll } from '#lib/api/poll.svelte.js';
import type { BulkKind } from '#lib/api/types/groups.js';
import { auth } from '#lib/stores/auth.svelte.js';
import { parseGroupFilter, withGroupParam, type GroupFilter } from './sections.js';
import { groupsOf, loadGroups } from './store.svelte.js';

const perms = {
	sites: 'sites.manage',
	ssl: 'sites.manage',
	servers: 'servers.manage',
	heartbeats: 'heartbeats.manage'
} as const;

export function useGroups(slug: () => string, kind: () => BulkKind) {
	const res = poll((signal) => loadGroups(slug(), signal), 30_000);
	$effect(() => {
		void slug();
		return res.start();
	});
	const groups = $derived(groupsOf(slug()) ?? []);
	/** The groups were never read: the list shows none, which does not mean there are none. */
	const failure = $derived(groupsOf(slug()) ? null : res.error);
	const filter = $derived(parseGroupFilter(page.url.searchParams.get('group'), groups));

	const setFilter = (v: GroupFilter) =>
		void goto(withGroupParam(page.url.href, v), { replace: true, reset: false });

	/** May select and act on the list's items. */
	const canSelect = $derived(auth.can(slug(), perms[kind()]));
	/** May create, rename and delete groups (S17-GRP-2). */
	const canManage = $derived(auth.can(slug(), 'groups.manage'));

	return {
		get canSelect() {
			return canSelect;
		},
		get canManage() {
			return canManage;
		},
		get groups() {
			return groups;
		},
		get failure() {
			return failure;
		},
		retry: res.refresh,
		get filter() {
			return filter;
		},
		setFilter
	};
}
