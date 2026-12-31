// Agent config of a server as form values (S3-CFG-1), shared by the add dialog and the settings tab.
import type { Server, ServerPatch } from '#lib/api/types/servers.js';
import { DEFAULT_MOUNTS_EXCLUDE, listText, parseList } from './metrics.js';

type ConfigKey =
	| 'docker_enabled'
	| 'docker_alert_removed'
	| 'docker_history'
	| 'sample_interval_s'
	| 'send_interval_s'
	| 'disk_interval_s'
	| 'mounts_exclude'
	| 'nic_exclude';

/** Lists are comma-separated text while edited. */
export type ConfigForm = Omit<Pick<Server, ConfigKey>, 'mounts_exclude' | 'nic_exclude'> & {
	mounts_exclude: string;
	nic_exclude: string;
};

/** The hub's column defaults for a new server (migration 0008). */
export const DEFAULT_CONFIG: ConfigForm = {
	docker_enabled: false,
	docker_alert_removed: false,
	docker_history: false,
	sample_interval_s: 10,
	send_interval_s: 30,
	disk_interval_s: 60,
	mounts_exclude: listText(DEFAULT_MOUNTS_EXCLUDE),
	nic_exclude: listText(['lo', 'veth*', 'docker*', 'br-*'])
};

export function configForm(s: Pick<Server, ConfigKey>): ConfigForm {
	return {
		docker_enabled: s.docker_enabled,
		docker_alert_removed: s.docker_alert_removed,
		docker_history: s.docker_history,
		sample_interval_s: s.sample_interval_s,
		send_interval_s: s.send_interval_s,
		disk_interval_s: s.disk_interval_s,
		mounts_exclude: listText(s.mounts_exclude),
		nic_exclude: listText(s.nic_exclude)
	};
}

/** The PATCH body that turns config `a` into `b`: changed fields only. */
export function configPatch(a: ConfigForm, b: ConfigForm): ServerPatch {
	const p: ServerPatch = {};
	if (a.docker_enabled !== b.docker_enabled) p.docker_enabled = b.docker_enabled;
	if (a.docker_alert_removed !== b.docker_alert_removed)
		p.docker_alert_removed = b.docker_alert_removed;
	if (a.docker_history !== b.docker_history) p.docker_history = b.docker_history;
	for (const k of ['sample_interval_s', 'send_interval_s', 'disk_interval_s'] as const)
		if (a[k] !== b[k]) p[k] = Number(b[k]);
	if (a.mounts_exclude !== b.mounts_exclude) p.mounts_exclude = parseList(b.mounts_exclude);
	if (a.nic_exclude !== b.nic_exclude) p.nic_exclude = parseList(b.nic_exclude);
	return p;
}
