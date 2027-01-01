// API tokens (docs/spec/impl/stage-26/00-public-api.md).
import type { ApiToken } from '#lib/api/types/account.js';
import type { Permission } from '#lib/api/types/core.js';

/** The permission keys a token may carry (S26-TOK-2). */
export const TOKEN_PERMISSIONS: Permission[] = [
	'sites.manage',
	'servers.manage',
	'heartbeats.manage',
	'groups.manage',
	'maintenance.manage',
	'status.manage',
	'errors.projects',
	'errors.triage',
	'alerts.manage',
	'backups.manage'
];

export const isExpired = (token: ApiToken, now = Date.now()): boolean =>
	token.expires_ms !== null && token.expires_ms <= now;

/** The areas a token changes, as the permission groups name them; none for one that only reads. */
export const tokenAreas = (keys: Permission[]): string[] => [
	...new Set(TOKEN_PERMISSIONS.filter((k) => keys.includes(k)).map((k) => k.split('.')[0] ?? k))
];

/** A command that tries the token: it lists the sites of the workspace. */
export const tryCommand = (origin: string, slug: string, secret: string): string =>
	[
		`TOKEN=${secret}`,
		'curl -H "Authorization: Bearer $TOKEN" \\',
		`  ${origin}/api/watchet/w/${slug}/sites`
	].join('\n');

/** A command that connects Claude Code to the hub with the token (S27-UI-1). */
export const connectCommand = (origin: string, secret: string): string =>
	[
		`TOKEN=${secret}`,
		`claude mcp add --transport http watchet ${origin}/api/watchet/mcp \\`,
		'  --header "Authorization: Bearer $TOKEN"'
	].join('\n');
