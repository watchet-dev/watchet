// The workspace id behind a slug: confirm targets and some routes need it. Members find it in
// /me; a hub admin who did not join reads the workspace list.
import { all } from '#lib/api/http.js';
import type { Workspace, WorkspaceRef } from '#lib/api/types/core.js';
import { auth } from '#lib/stores/auth.svelte.js';

/** What both sources give: the admin list has no `totp_required`. */
export type WorkspaceSummary = Pick<WorkspaceRef, 'id' | 'slug' | 'name' | 'status'>;

export async function resolveWorkspace(slug: string): Promise<WorkspaceSummary | null> {
	const m = auth.me?.memberships.find((x) => x.workspace.slug === slug);
	if (m) return m.workspace;
	if (!auth.isAdmin) return null;
	const list = await all<Workspace>('/workspaces');
	return list.find((w) => w.slug === slug) ?? null;
}
