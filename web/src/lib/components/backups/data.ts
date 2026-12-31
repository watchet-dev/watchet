// Requests and grouping of the backups screens (docs/spec/impl/stage-5/03-api.md, routes 131–144 and 155).
import { byIds } from '#lib/api/batch.js';
import { all, api, confirm, ws } from '#lib/api/http.js';
import type {
	BackupServerRef,
	Job,
	JobPatch,
	MaintainAccepted,
	ReadToken,
	Repo,
	Run,
	RunAccepted,
	Storage,
	ServerKey,
	Target,
	TargetLogin,
	TargetProposal,
	TargetStatus
} from '#lib/api/types/backups.js';
import { requestId } from './format.js';
import { keyOf, type KeyForm } from './targets.js';

const path = (slug: string, p: string) => ws(slug, `/backups${p}`);
const enc = encodeURIComponent;

export const STRIP = 14;

export type Overview = {
	servers: BackupServerRef[];
	jobs: Job[];
	repos: Repo[];
	storage: Storage;
	runs: Record<string, Run[]>;
};

export async function loadOverview(slug: string, signal: AbortSignal): Promise<Overview> {
	const [servers, jobs, repos, storage] = await Promise.all([
		all<BackupServerRef>(ws(slug, '/servers')),
		all<Job>(path(slug, '/jobs')),
		all<Repo>(path(slug, '/repos')),
		api.get<Storage>(path(slug, '/storage'), { signal })
	]);
	const runs = await byIds(
		jobs.map((j) => j.id),
		(part) =>
			api.get<Record<string, Run[]>>(path(slug, '/runs'), {
				query: { job_ids: part.join(','), limit: STRIP },
				signal
			})
	);
	return { servers, jobs, repos, storage, runs };
}

export type Group = {
	serverId: string;
	serverName: string;
	/** false for an archived repository whose server was deleted. */
	live: boolean;
	repo: Repo | null;
	jobs: Job[];
};

/** One group per live server (with or without sources), then archived repositories; by name. */
export function groupByServer(o: Pick<Overview, 'servers' | 'jobs' | 'repos'>): Group[] {
	const out = new Map<string, Group>();
	for (const s of o.servers)
		out.set(s.id, { serverId: s.id, serverName: s.name, live: true, repo: null, jobs: [] });
	for (const r of o.repos) {
		// A frozen repository (the target changed) is a group of its own beside the active one.
		const own = r.server_live && !r.frozen;
		const key = own ? r.server_id : `repo:${r.id}`;
		const g = out.get(key) ?? {
			serverId: r.server_id,
			serverName: r.server_name,
			live: own,
			repo: null,
			jobs: []
		};
		g.repo = r;
		out.set(key, g);
	}
	for (const j of o.jobs) {
		const g = out.get(j.server_id) ?? {
			serverId: j.server_id,
			serverName: j.server_name,
			live: true,
			repo: null,
			jobs: []
		};
		g.jobs.push(j);
		out.set(j.server_id, g);
	}
	return [...out.values()].sort(
		(a, b) => Number(b.live) - Number(a.live) || a.serverName.localeCompare(b.serverName)
	);
}

/** The servers of the groups for the filter, each once: a server has a second group for its frozen repository. */
export const filterServers = (groups: Group[]): { id: string; name: string }[] =>
	[...new Map(groups.map((g) => [g.serverId, g.serverName]))].map(([id, name]) => ({ id, name }));

export const getJob = (slug: string, id: string, signal?: AbortSignal) =>
	api.get<Job>(path(slug, `/jobs/${enc(id)}`), { signal });

export const patchJob = (slug: string, id: string, body: JobPatch) =>
	api.patch<Job>(path(slug, `/jobs/${enc(id)}`), body);

export const cancelPending = (slug: string, id: string) =>
	api.post<Job>(path(slug, `/jobs/${enc(id)}/cancel-pending`), {});

export const runNow = (slug: string, id: string, key = requestId()) =>
	api.post<RunAccepted>(path(slug, `/jobs/${enc(id)}/run`), { request_id: key });

export const maintain = (slug: string, repoId: string, key = requestId()) =>
	api.post<MaintainAccepted>(path(slug, `/repos/${enc(repoId)}/maintain`), { request_id: key });

export async function allowLargeCleanup(slug: string, repoId: string, password: string, code = '') {
	const token = await confirm(password, 'backup.allow_large_cleanup', repoId, code);
	return api.post<Repo>(
		path(slug, `/repos/${enc(repoId)}/allow-large-cleanup`),
		{},
		{ confirm: token }
	);
}

/** A 1 h read token; with `asOf` it sees the repository as it was then (S5-API-6, S5-TOK-5). */
/** Closes the repository's open maintenance and check alerts by hand (S5-API-12). */
export async function resolveMaintenanceAlerts(slug: string, repoId: string, password: string) {
	const token = await confirm(password, 'backup.resolve_alerts', repoId);
	return api.post<Repo>(path(slug, `/repos/${enc(repoId)}/resolve-alerts`), {}, { confirm: token });
}

export async function issueReadToken(
	slug: string,
	repoId: string,
	password: string,
	asOf: number | null = null,
	code = ''
) {
	const token = await confirm(password, 'backup.read_access', repoId, code);
	return api.post<ReadToken>(
		path(slug, `/repos/${enc(repoId)}/read-token`),
		asOf == null ? {} : { as_of_ms: asOf },
		{ confirm: token }
	);
}

export const runsPath = (slug: string, jobId: string) => path(slug, `/jobs/${enc(jobId)}/runs`);
export const jobSnapshotsPath = (slug: string, jobId: string) =>
	path(slug, `/jobs/${enc(jobId)}/snapshots`);
export const repoSnapshotsPath = (slug: string, repoId: string) =>
	path(slug, `/repos/${enc(repoId)}/snapshots`);

export const getTarget = (slug: string, signal?: AbortSignal) =>
	api.get<TargetStatus>(path(slug, '/target'), { signal });

/** Proposes a new storage target behind the password; the token is bound to the workspace id (S14-API-3). */
export async function proposeTarget(
	slug: string,
	workspaceId: string,
	body: TargetProposal,
	password: string,
	code = ''
) {
	const token = await confirm(password, 'backup.target_propose', workspaceId, code);
	return api.post<Target>(path(slug, '/target'), body, { confirm: token });
}

/** Replaces the access key of the workspace's own bucket behind the password (S14-API-8). */
export async function replaceTargetKey(
	slug: string,
	workspaceId: string,
	form: KeyForm,
	password: string,
	code = ''
) {
	const token = await confirm(password, 'backup.target_key', workspaceId, code);
	return api.post<Target>(path(slug, '/target/key'), keyOf(form), { confirm: token });
}

/** Reads an SFTP server's host key to compare; nothing else is sent to the server (S19-API-2). */
export const readHostKey = (slug: string, host: string, port: number) =>
	api.post<ServerKey>(path(slug, '/target/host-key'), { host, port });

/** The public key to install on an SFTP server; the same one until a storage uses it (S19-API-3). */
export const getSshKey = async (slug: string) =>
	(await api.post<{ public_key: string }>(path(slug, '/target/ssh-key'), {})).public_key;

/** Replaces the sign-in or the host key of the current SFTP server behind the password (S19-API-4). */
export async function replaceTargetLogin(
	slug: string,
	workspaceId: string,
	body: TargetLogin,
	password: string,
	code = ''
) {
	const token = await confirm(password, 'backup.target_key', workspaceId, code);
	return api.post<Target>(path(slug, '/target/login'), body, { confirm: token });
}

export const cancelTarget = (slug: string) => api.post<Target>(path(slug, '/target/cancel'), {});
