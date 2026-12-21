// Alert kinds the hub registers (stages 1–5 and 12) and how the UI names them. An unknown kind (a module added
// later) shows its raw name made readable, so a new kind never breaks a screen.
import { t } from '#lib/i18n/index.svelte.js';

const known = new Set([
	'hub_health',
	'workspace_admin_joined',
	'workspace_owner_changed',
	'site_down',
	'site_degraded',
	'heartbeat_down',
	'ssl_expiry',
	'ssl_invalid',
	'ssl_unreachable',
	'domain_expiry',
	'server_offline',
	'cpu',
	'mem',
	'swap',
	'disk',
	'load',
	'container_down',
	'error_new_issue',
	'error_regression',
	'backup_failed',
	'backup_missed',
	'backup_check_failed',
	'backup_maintenance_failed',
	'backup_unexpected_delete',
	'backup_mass_delete',
	'backup_large_cleanup_allowed',
	'backup_retention_lowered',
	'backup_read_access',
	'backup_storage_low',
	'backup_shrunk',
	'backup_target_proposed',
	'backup_target_approved',
	'backup_target_cancelled',
	'backup_target_applied',
	'backup_target_failed',
	'backup_target_key_replaced',
	'backup_target_review'
]);

const readable = (s: string) => {
	const r = s.replaceAll('_', ' ');
	return r.charAt(0).toUpperCase() + r.slice(1);
};

export const kindLabel = (kind: string) =>
	known.has(kind) ? t(`alerts.kind.${kind}`) : readable(kind);

/** Kinds whose threshold is a percentage. */
const percent = new Set(['cpu', 'mem', 'swap', 'disk']);
export const thresholdUnit = (kind: string) => (percent.has(kind) ? '%' : '');

const sources = new Set([
	'site',
	'heartbeat',
	'ssl',
	'server',
	'error_project',
	'backup_job',
	'backup_repo',
	'workspace',
	'hub'
]);
export const sourceLabel = (type: string) =>
	sources.has(type) ? t(`alerts.source.${type}`) : readable(type);
