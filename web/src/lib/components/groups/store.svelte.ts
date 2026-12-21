// The groups of each workspace, shared by the lists, the forms and the groups dialog, so a group
// made in one place shows in the others without another request.
import { SvelteMap } from 'svelte/reactivity';
import type { Group } from '#lib/api/types/groups.js';
import { listGroups } from './api.js';

const cache = new SvelteMap<string, Group[]>();

/** The loaded groups of a workspace; undefined before the first answer. */
export const groupsOf = (slug: string): Group[] | undefined => cache.get(slug);

export async function loadGroups(slug: string, signal?: AbortSignal): Promise<Group[]> {
	const items = await listGroups(slug, signal);
	cache.set(slug, items);
	return items;
}
