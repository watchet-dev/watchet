// Audit log helpers (S0-AUD-1): action filter values, the request of a page, and a one-line view of `meta`.
import { ws } from '#lib/api/http.js';

/**
 * Prefixes of every action the hub writes to a workspace's log, offered in the filter; the hub also
 * accepts any exact action name.
 */
export const ACTION_PREFIXES = [
	'member.',
	'invite.',
	'workspace.',
	'site.',
	'ssl.',
	'server.',
	'error_project.',
	'error_issue.',
	'channel.',
	'rule.',
	'incident.',
	'maintenance.',
	'status.',
	'reports.',
	'backup_job.',
	'backup_repo.'
];

/** Prefixes of the hub-wide log: hub-level actions, and the workspace metadata it shows. */
export const HUB_ACTION_PREFIXES = [
	'workspace.',
	'member.',
	'invite.',
	'user.',
	'auth.',
	'account.',
	'session.',
	'settings.',
	'selfbackup.',
	'key.',
	'hub.',
	'channel.',
	'rule.',
	'incident.',
	'backup_repo.'
];

export type AuditFilters = { action: string; workspace: string };

/** One page of a workspace's log (`slug`), or of the hub-wide log, which alone filters by workspace slug. */
export function auditQuery(slug: string | undefined, f: AuditFilters, cursor: string | null) {
	return {
		path: slug ? ws(slug, '/audit') : '/audit',
		query: {
			action: f.action || undefined,
			workspace: (!slug && f.workspace) || undefined,
			cursor,
			limit: 50
		}
	};
}

/** "from: developer · to: observer"; nested values as compact JSON. */
export function metaLine(meta: Record<string, unknown>): string {
	return Object.entries(meta)
		.map(([k, v]) => `${k}: ${typeof v === 'string' ? v : JSON.stringify(v)}`)
		.join(' · ');
}

/**
 * Who pressed a button in a Telegram alert (S16-TG-7): the name the hub stored in `meta.by`; '' for the
 * object's own entry of a mute press, which carries no name.
 */
export const telegramName = (meta: Record<string, unknown>): string =>
	typeof meta.by === 'string' ? meta.by : '';

/** Normalizes the filter input: trimmed, lower-case. */
export function actionFilter(input: string): string {
	return input.trim().toLowerCase();
}
