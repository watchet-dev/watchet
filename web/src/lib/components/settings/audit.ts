// Audit log helpers (S0-AUD-1): action filter values, the route of a log, and an entry in words (S0-AUD-4).
import { ws } from '#lib/api/http.js';
import { has, t } from '#lib/i18n/index.svelte.js';
import { formatDateTime } from '#lib/utils/time.js';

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
	'heartbeat.',
	'group.',
	'error_project.',
	'error_issue.',
	'channel.',
	'rule.',
	'incident.',
	'maintenance.',
	'status.',
	'reports.',
	'backup_job.',
	'backup_repo.',
	'backup_target.'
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
	'smtp.',
	'telegram_bot.',
	'selfbackup.',
	'key.',
	'hub.',
	'channel.',
	'rule.',
	'incident.',
	'backup_repo.'
];

export type AuditFilters = { action: string; workspace: string };

/** The route of a workspace's log (`slug`), or of the hub-wide log, which alone filters by workspace slug. */
export function auditPath(slug: string | undefined, f: AuditFilters): string {
	const q = new URLSearchParams();
	if (f.action) q.set('action', f.action);
	if (!slug && f.workspace) q.set('workspace', f.workspace);
	const query = q.toString();
	return (slug ? ws(slug, '/audit') : '/audit') + (query ? `?${query}` : '');
}

/** The action in words; the code itself for one this page does not know. */
export const actionLabel = (action: string): string =>
	has(`audit.action.${action}`) ? t(`audit.action.${action}`) : action;

/** `alert_after_s` → "alert after s", for a detail the catalog does not name. */
const metaLabel = (key: string): string =>
	has(`audit.meta.${key}`) ? t(`audit.meta.${key}`) : key.replaceAll('_', ' ');

/** Below it an `_ms` number is a duration, such as `timeout_ms`, not a time. */
const DATE_MS = Date.UTC(2020, 0);

function metaText(key: string, v: string | number | boolean): string {
	if (typeof v === 'boolean') return t(v ? 'audit.yes' : 'audit.no');
	if (typeof v === 'number') return key.endsWith('_ms') && v > DATE_MS ? formatDateTime(v) : `${v}`;
	if (key === 'fields') return metaLabel(v);
	if (key.endsWith('role') && has(`shell.role.${v}`)) return t(`shell.role.${v}`);
	if (key.endsWith('permissions') && has(`settings.perm.${v}`)) return t(`settings.perm.${v}`);
	if ((key === 'kind' || key === 'kinds') && has(`alerts.kind.${v}`)) return t(`alerts.kind.${v}`);
	return v;
}

function metaValue(key: string, v: unknown): string {
	if (v == null || v === '') return '';
	if (Array.isArray(v)) return v.map((x) => metaValue(key, x)).join(', ');
	if (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean')
		return metaText(key, v);
	const o = v as Record<string, unknown>;
	// A change: the key that holds it names the values.
	if (Object.keys(o).every((k) => k === 'from' || k === 'to'))
		return `${metaValue(key, o.from) || '—'} → ${metaValue(key, o.to) || '—'}`;
	return metaLine(o, ', ');
}

/** "role: Developer → Observer · changed: name, group": the details of an entry; empty ones are left out. */
export function metaLine(meta: Record<string, unknown>, separator = ' · '): string {
	// The change of the entry itself: a new name, role or owner.
	if ('from' in meta && 'to' in meta) {
		const { from, to, ...rest } = meta;
		return [metaValue('role', { from, to }), metaLine(rest)].filter(Boolean).join(separator);
	}
	return Object.entries(meta)
		.map(([k, v]) => [metaLabel(k), metaValue(k, v)])
		.filter(([, v]) => v)
		.map(([k, v]) => `${k}: ${v}`)
		.join(separator);
}

/**
 * Who pressed a button in a Telegram alert (S16-TG-7): the name the hub stored in `meta.by`; '' for the
 * object's own entry of a mute press, which carries no name.
 */
export const telegramName = (meta: Record<string, unknown>): string =>
	typeof meta.by === 'string' ? meta.by : '';
