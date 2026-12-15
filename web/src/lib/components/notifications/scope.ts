// The alerting routes exist twice with the same handlers: under a workspace, and under /hub for the
// hub's own channels, rules, incidents and deliveries (admins only). `slug` null means the hub.
import { ws } from '#lib/api/http.js';

export const alertsPath = (slug: string | null, path: string) =>
	slug === null ? `/hub${path}` : ws(slug, path);
