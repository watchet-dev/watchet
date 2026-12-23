// What the forms of the Reports page pick from: groups, sites and channels, read once per workspace.
import { all, ws } from '#lib/api/http.js';
import type { Channel } from '#lib/api/types/notifications.js';
import { listGroups } from '#lib/components/groups/api.js';

export type Named = { id: string; name: string };

export class ReportOptions {
	groups = $state.raw<Named[]>([]);
	sites = $state.raw<Named[]>([]);
	channels = $state.raw<Named[]>([]);
	ready = $state(false);
	error = $state.raw<unknown>(null);

	constructor(private slug: string) {}

	load = async () => {
		this.error = null;
		try {
			[this.groups, this.sites, this.channels] = await Promise.all([
				listGroups(this.slug),
				all<Named>(ws(this.slug, '/sites')),
				all<Channel>(ws(this.slug, '/channels'))
			]);
			this.ready = true;
		} catch (e) {
			this.error = e;
		}
	};
}

export const nameOf = (items: Named[], id: string) => items.find((x) => x.id === id)?.name ?? id;
