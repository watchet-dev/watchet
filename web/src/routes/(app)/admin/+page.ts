import { redirect } from '@sveltejs/kit';

/** Administration has no page of its own: it opens on its first section. */
export const load = () => redirect(307, '/admin/workspaces');
