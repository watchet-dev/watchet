// Workspace quotas (stage-1 03-api.md, S1-API-8), shared by the admin's limits form and the
// overview's usage card. Labels are `common.quota.<name>`; a quota the UI does not know has none.

/** The quotas the UI can name, in display order. */
export const QUOTAS = [
	'sites',
	'heartbeats',
	'ssl_targets',
	'servers',
	'error_projects',
	'channels',
	'emails_day',
	'backup_gb',
	'status_pages'
] as const;

export type Quota = (typeof QUOTAS)[number];

export const isQuota = (name: string): name is Quota => QUOTAS.some((q) => q === name);

/** The one quota set in whole GiB; the others count objects. */
export const GIB_QUOTA: Quota = 'backup_gb';

export const GIB = 1024 ** 3;
