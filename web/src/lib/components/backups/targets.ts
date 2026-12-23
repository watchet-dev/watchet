// Storage targets of a workspace (stage 14, S14-UI-1): the bucket form, the failed-probe step,
// where a repository lives, and the progress of a move.
import { ApiError } from '#lib/api/http.js';
import type {
	ProbeStep,
	Repo,
	Target,
	TargetKey,
	TargetProposal,
	TargetStatus
} from '#lib/api/types/backups.js';

export type KeyForm = { accessKeyId: string; secretAccessKey: string };

export type BucketForm = KeyForm & {
	name: string;
	endpoint: string;
	region: string;
	bucket: string;
	prefix: string;
	pathStyle: boolean;
};

export const emptyKeyForm = (): KeyForm => ({ accessKeyId: '', secretAccessKey: '' });

/** An empty form with path style on; the hub reads an empty region as us-east-1 (S14-API-3). */
export const emptyBucketForm = (): BucketForm => ({
	name: '',
	endpoint: '',
	region: '',
	bucket: '',
	prefix: '',
	pathStyle: true,
	...emptyKeyForm()
});

export const keyOf = (f: KeyForm): TargetKey => ({
	access_key_id: f.accessKeyId.trim(),
	secret_access_key: f.secretAccessKey.trim()
});

/** The POST body, every text field trimmed: S3 secret keys hold no spaces, so one pasted with a newline still works. */
export function proposalOf(kind: 'hub' | 'bucket', f: BucketForm): TargetProposal {
	if (kind === 'hub') return { kind: 'hub' };
	return {
		kind: 'bucket',
		name: f.name.trim(),
		endpoint: f.endpoint.trim(),
		region: f.region.trim(),
		bucket: f.bucket.trim(),
		prefix: f.prefix.trim(),
		path_style: f.pathStyle,
		...keyOf(f)
	};
}

/** API names of the required fields still empty; the hub stays the judge of their content. */
export function missingFields(f: BucketForm): string[] {
	const out: string[] = [];
	if (!f.name.trim()) out.push('name');
	if (!f.endpoint.trim()) out.push('endpoint');
	if (!f.bucket.trim()) out.push('bucket');
	return [...out, ...missingKeyFields(f)];
}

export const missingKeyFields = (f: KeyForm): string[] =>
	Object.entries(keyOf(f)).flatMap(([name, value]) => (value ? [] : [name]));

const APPLY_ERRORS: readonly string[] = [
	'old_denied',
	'old_missing',
	'old_unreachable',
	'old_blocked',
	'old_failed',
	'old_host_key',
	'old_full',
	'new_denied',
	'new_missing',
	'new_unreachable',
	'new_blocked',
	'new_failed',
	'new_host_key',
	'new_full'
];

/** The catalog key of why a change could not be applied (S14-TGT-12); a class this page does not know is the hub's. */
export const applyErrorKey = (code: string): string =>
	`backups.target.apply.${APPLY_ERRORS.includes(code) ? code : 'hub_failed'}`;

const STEPS: readonly string[] = [
	'put',
	'read',
	'list',
	'delete',
	'versioning',
	'versions',
	'connect',
	'host_key',
	'login',
	'sftp',
	'folder'
];

/** The step and the code, S3's or of an SFTP server's check, of a 422 `probe_failed` (S14-API-3), else null. */
export function probeFailure(e: unknown): { step: ProbeStep; code: string } | null {
	if (!(e instanceof ApiError) || e.code !== 'probe_failed') return null;
	const f = e.fields.step;
	if (!f || !STEPS.includes(f.code)) return null;
	return { step: f.code as ProbeStep, code: f.message };
}

export type ProbeCause =
	'denied' | 'key' | 'secret' | 'region' | 'bucket' | 'network' | 'unsupported';

// S3 error codes whose cause the dialog can name, with what to fix; `request_failed` is the hub's own code for a
// storage it could not reach.
const CAUSES = new Map<string, ProbeCause>([
	['AccessDenied', 'denied'],
	['Forbidden', 'denied'],
	['AllAccessDisabled', 'denied'],
	['InvalidAccessKeyId', 'key'],
	['SignatureDoesNotMatch', 'secret'],
	['AuthorizationHeaderMalformed', 'region'],
	['PermanentRedirect', 'region'],
	['NoSuchBucket', 'bucket'],
	['request_failed', 'network'],
	['NotImplemented', 'unsupported']
]);

/** Why a probe failed, from its S3 code; null when the code tells nothing more than itself. */
export function probeCause(code: string): ProbeCause | null {
	return CAUSES.get(code) ?? null;
}

/** Dumps are in hub storage although a hub admin turned it off for this workspace: backups do not run. */
export const hubStorageOff = (s: Pick<TargetStatus, 'current' | 'hub_storage'>): boolean =>
	!s.hub_storage && s.current === null;

export type RepoPlace = 'hub_disk' | 'hub_bucket' | 'own_bucket' | 'own_server';

export function repoPlace(r: Pick<Repo, 'target' | 'storage'>): RepoPlace {
	if (r.target === 'bucket') return 'own_bucket';
	if (r.target === 'sftp') return 'own_server';
	return r.storage === 'bucket' ? 'hub_bucket' : 'hub_disk';
}

/** Whole percent of a move's progress, 0 when there is nothing to copy. */
export function movePercent(done: number, total: number): number {
	if (total <= 0) return 0;
	return Math.min(100, Math.floor((done / total) * 100));
}

export type PendingPhase = 'proposed' | 'approved' | 'due';

/** `due`: approved and past its time, applied at the next run once no backup is running. */
export function pendingPhase(t: Pick<Target, 'state' | 'effective_ms'>, now: number): PendingPhase {
	if (t.state !== 'approved') return 'proposed';
	return t.effective_ms != null && t.effective_ms <= now ? 'due' : 'approved';
}

/** How many pending changes still wait for a hub admin's approval: the count in the admin menu. */
export function awaitingApproval(list: readonly Pick<Target, 'state'>[] | undefined): number {
	return list?.filter((t) => t.state !== 'approved').length ?? 0;
}

/** The catalog suffix of a bucket's versioning state as S3 reports it ("" when never enabled). */
export function versioningKey(state: string): 'on' | 'suspended' | 'unknown' | 'off' {
	if (state === 'Enabled') return 'on';
	if (state === 'Suspended') return 'suspended';
	if (state === 'Unknown') return 'unknown';
	return 'off';
}

/** A bucket not known to keep deleted objects as versions: what is deleted there is gone for good. */
export function deletionIsFinal(t: Pick<Target, 'kind' | 'versioning'>): boolean {
	return t.kind === 'bucket' && versioningKey(t.versioning) !== 'on';
}
