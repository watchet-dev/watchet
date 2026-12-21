// The private-targets and hub-storage flags of each workspace for the admin list. GET /workspaces does not carry them,
// so the list reads each live workspace's limits (GET /workspaces/{id}/limits) once; a save in the
// limits dialog puts the new value in place.
import { api } from '#lib/api/http.js';
import type { Workspace, WorkspaceLimits } from '#lib/api/types/admin.js';
import { unknownPrivate } from './limits.js';

export class PrivateTargets {
	flags = $state<Record<string, boolean>>({});
	/** allow_hub_storage by workspace id, read with the same request. */
	hubFlags = $state<Record<string, boolean>>({});
	/** Ids with a request in flight; not reactive, it only stops double requests. */
	#loading: Record<string, boolean> = {};

	/** Reads the flag of every live workspace not known yet. A failed read stays unknown (the row
	 * shows "—") and is tried again on the list's next refresh. */
	sync(items: Workspace[]) {
		for (const id of unknownPrivate(items, this.flags)) {
			if (this.#loading[id]) continue;
			this.#loading[id] = true;
			const done = () => delete this.#loading[id];
			api.get<WorkspaceLimits>(`/workspaces/${encodeURIComponent(id)}/limits`).then((l) => {
				this.flags[id] = l.allow_private_targets;
				this.hubFlags[id] = l.allow_hub_storage;
				done();
			}, done);
		}
	}

	set(l: WorkspaceLimits) {
		this.flags[l.workspace_id] = l.allow_private_targets;
		this.hubFlags[l.workspace_id] = l.allow_hub_storage;
	}
}
