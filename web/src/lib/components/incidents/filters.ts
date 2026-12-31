// Filters of a workspace's incident list (stage-1 route 55, S1-API-6): state, source type, one source
// object, and kind. The hub answers 400 to a kind it has not registered, so the kind list is the
// registered workspace kinds (hub-level ones never reach a workspace).
import { ws } from '#lib/api/http.js';

/** Workspace alert kinds and their source type, as the hub registers them (stages 1–5 and 12). */
const KIND_SOURCE: Record<string, string> = {
	workspace_admin_joined: 'workspace',
	workspace_owner_changed: 'workspace',
	alert_flood: 'workspace',
	channel_failing: 'channel',
	site_down: 'site',
	site_degraded: 'site',
	heartbeat_down: 'heartbeat',
	ssl_expiry: 'ssl',
	ssl_invalid: 'ssl',
	ssl_unreachable: 'ssl',
	domain_expiry: 'ssl',
	server_offline: 'server',
	cpu: 'server',
	mem: 'server',
	swap: 'server',
	disk: 'server',
	load: 'server',
	cpu_temp: 'server',
	disk_temp: 'server',
	container_down: 'server',
	error_new_issue: 'error_project',
	error_regression: 'error_project',
	error_spike: 'error_project',
	backup_failed: 'backup_job',
	backup_missed: 'backup_job',
	backup_retention_lowered: 'backup_job',
	backup_shrunk: 'backup_job',
	backup_source_removed: 'backup_job',
	backup_files_damaged: 'backup_repo',
	backup_target_proposed: 'workspace',
	backup_target_approved: 'workspace',
	backup_target_cancelled: 'workspace',
	backup_target_applied: 'workspace',
	backup_target_failed: 'workspace',
	backup_target_key_replaced: 'workspace',
	backup_target_low: 'workspace',
	backup_check_failed: 'backup_repo',
	backup_repository_missing: 'backup_repo',
	backup_maintenance_failed: 'backup_repo',
	backup_unexpected_delete: 'backup_repo',
	backup_mass_delete: 'backup_repo',
	backup_large_cleanup_allowed: 'backup_repo',
	backup_read_access: 'backup_repo'
};

export const INCIDENT_SOURCES = [
	'site',
	'heartbeat',
	'ssl',
	'server',
	'error_project',
	'backup_job',
	'backup_repo',
	'channel',
	'workspace'
];

export type IncidentFilters = { state: string; source: string; sourceId: string; kind: string };

/** Kinds offered for a source type; '' means every source. */
export const incidentKinds = (source: string) =>
	Object.keys(KIND_SOURCE).filter((k) => !source || KIND_SOURCE[k] === source);

/** The kind filter after the source changed: cleared when that source cannot have it. */
export const keepKind = (kind: string, source: string) =>
	kind && incidentKinds(source).includes(kind) ? kind : '';

export function incidentsPath(slug: string, f: IncidentFilters): string {
	const q = new URLSearchParams();
	if (f.state !== 'all') q.set('state', f.state);
	if (f.source) q.set('source_type', f.source);
	if (f.source && f.sourceId) q.set('source_id', f.sourceId);
	if (f.kind) q.set('kind', f.kind);
	const s = q.toString();
	return ws(slug, '/incidents') + (s ? `?${s}` : '');
}
