// Targets a per-target rule can point at, loaded per source type from that area's list route and cached
// for the page. A source type with no list route here offers no override.
import { all, ws } from '#lib/api/http.js';
import type {
	BackupJobRef,
	BackupRepoRef,
	ErrorProjectRef,
	HeartbeatRef,
	ServerRef,
	SiteRef,
	SSLTargetRef
} from '#lib/api/types/notifications.js';

export type Target = { id: string; label: string };

const sources: Record<string, (slug: string) => Promise<Target[]>> = {
	site: async (s) =>
		(await all<SiteRef>(ws(s, '/sites'))).map((r) => ({ id: r.id, label: r.name })),
	heartbeat: async (s) =>
		(await all<HeartbeatRef>(ws(s, '/heartbeats'))).map((r) => ({ id: r.id, label: r.name })),
	ssl: async (s) =>
		(await all<SSLTargetRef>(ws(s, '/ssl'))).map((r) => ({
			id: r.id,
			label: r.port === 443 ? r.host : `${r.host}:${r.port}`
		})),
	server: async (s) =>
		(await all<ServerRef>(ws(s, '/servers'))).map((r) => ({ id: r.id, label: r.name })),
	error_project: async (s) =>
		(await all<ErrorProjectRef>(ws(s, '/errors/projects'))).map((r) => ({
			id: r.id,
			label: r.name
		})),
	backup_job: async (s) =>
		(await all<BackupJobRef>(ws(s, '/backups/jobs'))).map((r) => ({
			id: r.id,
			label: `${r.source.name} · ${r.server_name}`
		})),
	backup_repo: async (s) =>
		(await all<BackupRepoRef>(ws(s, '/backups/repos'))).map((r) => ({
			id: r.id,
			label: r.server_name
		}))
};

export const canTarget = (type: string) => type in sources;

export class Targets {
	lists = $state<Record<string, Target[]>>({});
	/** Types with a request in flight; not reactive, it only stops double requests. */
	#loading: Record<string, boolean> = {};

	/** `slug` null: the hub scope, which has no objects to target. */
	constructor(private slug: string | null) {}

	/** Loads a type once; a failure leaves it unloaded so the next call retries. */
	async load(type: string) {
		const slug = this.slug;
		if (slug === null || !canTarget(type) || this.lists[type] || this.#loading[type]) return;
		this.#loading[type] = true;
		try {
			this.lists[type] = await sources[type](slug);
		} finally {
			delete this.#loading[type];
		}
	}

	label(type: string, id: string) {
		return this.lists[type]?.find((x) => x.id === id)?.label;
	}
}
