// Alert kinds the hub registers (stages 1–5 and 12) and how the UI names them. An unknown kind (a module added
// later) shows its raw name made readable, so a new kind never breaks a screen.
import { t } from '#lib/i18n/index.svelte.js';

const known = new Set([
	'hub_health',
	'selfbackup_failed',
	'hub_channel_failing',
	'channel_failing',
	'alert_flood',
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
	'cpu_temp',
	'disk_temp',
	'container_down',
	'error_new_issue',
	'error_regression',
	'error_spike',
	'backup_failed',
	'backup_missed',
	'backup_check_failed',
	'backup_repository_missing',
	'backup_maintenance_failed',
	'backup_unexpected_delete',
	'backup_mass_delete',
	'backup_large_cleanup_allowed',
	'backup_retention_lowered',
	'backup_read_access',
	'backup_storage_low',
	'backup_bucket_unversioned',
	'backup_shrunk',
	'backup_source_removed',
	'backup_files_damaged',
	'backup_target_proposed',
	'backup_target_approved',
	'backup_target_cancelled',
	'backup_target_applied',
	'backup_target_failed',
	'backup_target_key_replaced',
	'backup_target_low',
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
/** Kinds whose threshold is in °C (S3-THR-8). */
const celsius = new Set(['cpu_temp', 'disk_temp']);
export const thresholdUnit = (kind: string) =>
	percent.has(kind) ? '%' : celsius.has(kind) ? '°C' : '';

/** Kinds the hub compares with a threshold (S3-THR-1). It goes by the kind: a rule stored with 0 needs the field too. */
export const hasThreshold = (kind: string) =>
	percent.has(kind) || celsius.has(kind) || kind === 'load';

/**
 * The override of "Certificate expires" holds the warning days of one certificate; 0 or none means the common ones, which
 * a hub admin sets (S23-WRN-2).
 */
export const hasWarnDays = (kind: string) => kind === 'ssl_expiry';

/** A threshold the hub evaluates: above 0, and at most 100 for a percentage (S3-THR-1). */
export const validThreshold = (kind: string, n: number | null | undefined) =>
	n != null && n > 0 && (!percent.has(kind) || n <= 100);

/** What is wrong with a threshold that is not valid. */
export const thresholdMessage = (kind: string) =>
	t(`notifications.rule.threshold_${percent.has(kind) ? 'percent' : 'positive'}`);

const sources = new Set([
	'site',
	'heartbeat',
	'ssl',
	'server',
	'error_project',
	'backup_job',
	'backup_repo',
	'channel',
	'workspace',
	'hub'
]);
export const sourceLabel = (type: string) =>
	sources.has(type) ? t(`alerts.source.${type}`) : readable(type);
