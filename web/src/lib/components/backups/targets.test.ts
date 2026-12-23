import { describe, expect, it } from 'vitest';
import { ApiError } from '#lib/api/http.js';
import type { Repo, Target } from '#lib/api/types/backups.js';
import {
	applyErrorKey,
	awaitingApproval,
	emptyBucketForm,
	hubStorageOff,
	missingFields,
	missingKeyFields,
	movePercent,
	pendingPhase,
	probeCause,
	probeFailure,
	proposalOf,
	repoPlace,
	versioningKey,
	deletionIsFinal
} from './targets.js';

describe('proposalOf', () => {
	it('S14-UI-1 hub sends only the kind', () => {
		expect(proposalOf('hub', emptyBucketForm())).toEqual({ kind: 'hub' });
	});

	it('S14-UI-1 bucket starts with an empty region: the hub reads it as us-east-1', () => {
		expect(proposalOf('bucket', emptyBucketForm())).toMatchObject({ region: '' });
	});

	it('S14-UI-1 bucket trims the text fields, the secret key too (S3 keys hold no spaces)', () => {
		const f = {
			...emptyBucketForm(),
			name: ' Off-site copy ',
			endpoint: ' https://s3.example.test ',
			region: ' auto ',
			bucket: ' dumps ',
			prefix: ' watchet/ ',
			accessKeyId: ' AKIA ',
			secretAccessKey: ' s3cret '
		};
		expect(proposalOf('bucket', f)).toEqual({
			kind: 'bucket',
			name: 'Off-site copy',
			endpoint: 'https://s3.example.test',
			region: 'auto',
			bucket: 'dumps',
			prefix: 'watchet/',
			path_style: true,
			access_key_id: 'AKIA',
			secret_access_key: 's3cret'
		});
	});
});

describe('missingFields', () => {
	it('S14-UI-1 names the empty required fields', () => {
		expect(missingFields(emptyBucketForm())).toEqual([
			'name',
			'endpoint',
			'bucket',
			'access_key_id',
			'secret_access_key'
		]);
	});

	it('S14-UI-1 a filled form misses nothing; prefix and region may be empty', () => {
		const f = {
			...emptyBucketForm(),
			name: 'Off-site',
			endpoint: 'https://s3.example.test',
			region: '',
			bucket: 'dumps',
			accessKeyId: 'AKIA',
			secretAccessKey: 'x'
		};
		expect(missingFields(f)).toEqual([]);
	});

	it('S14-UI-1 a secret key of only spaces is missing', () => {
		const f = {
			...emptyBucketForm(),
			name: 'Off-site',
			endpoint: 'https://s3.example.test',
			bucket: 'dumps',
			accessKeyId: 'AKIA',
			secretAccessKey: '  '
		};
		expect(missingFields(f)).toEqual(['secret_access_key']);
	});
});

describe('missingKeyFields', () => {
	it.each([
		['both when empty', '', '', ['access_key_id', 'secret_access_key']],
		['the ID when it is only spaces', ' ', 'x', ['access_key_id']],
		['the secret when it is only spaces', 'AKIA', ' ', ['secret_access_key']],
		['nothing when both are given', 'AKIA', 'x', []]
	])('S14-TGT-11 a new key misses %s', (_, accessKeyId, secretAccessKey, want) => {
		expect(missingKeyFields({ accessKeyId, secretAccessKey })).toEqual(want);
	});
});

describe('applyErrorKey', () => {
	it.each([
		['a class the hub sends', 'old_denied', 'backups.target.apply.old_denied'],
		['an unknown class', 'constructor', 'backups.target.apply.hub_failed']
	])('S14-TGT-12 %s has a text', (_, code, want) => {
		expect(applyErrorKey(code)).toBe(want);
	});
});

describe('name of an own bucket', () => {
	it('S14-UI-1 a name of only spaces is missing', () => {
		const f = {
			...emptyBucketForm(),
			name: '   ',
			endpoint: 'https://s3.example.test',
			bucket: 'dumps',
			accessKeyId: 'AKIA',
			secretAccessKey: 'x'
		};
		expect(missingFields(f)).toEqual(['name']);
	});
});

describe('hubStorageOff', () => {
	const own = { id: 'x' } as Target;

	it('S14-UI-1 is off when the workspace keeps dumps in hub storage without the switch', () => {
		expect(hubStorageOff({ current: null, hub_storage: false })).toBe(true);
	});

	it.each([
		['the switch is on', { current: null, hub_storage: true }],
		['it has its own bucket', { current: own, hub_storage: false }]
	])('S14-UI-1 is not off when %s', (_, s) => {
		expect(hubStorageOff(s)).toBe(false);
	});
});

describe('probeFailure', () => {
	const probe = (step: string, message: string) =>
		new ApiError(422, 'probe_failed', 'failed', { step: { code: step, message } });

	it('S14-UI-1 reads the step and the S3 code of a failed probe', () => {
		expect(probeFailure(probe('put', 'AccessDenied'))).toEqual({
			step: 'put',
			code: 'AccessDenied'
		});
		expect(probeFailure(probe('versions', 'AccessDenied'))?.step).toBe('versions');
	});

	it.each([
		['another error code', new ApiError(409, 'invalid_state', 'x')],
		['a plain error', new Error('x')],
		['a probe error without a step', new ApiError(422, 'probe_failed', 'x')],
		['an unknown step', probe('chmod', 'AccessDenied')]
	])('S14-UI-1 %s is not a probe failure', (_, e) => {
		expect(probeFailure(e)).toBeNull();
	});
});

describe('probeCause', () => {
	it.each([
		['AccessDenied', 'denied'],
		['Forbidden', 'denied'],
		['AllAccessDisabled', 'denied'],
		['InvalidAccessKeyId', 'key'],
		['SignatureDoesNotMatch', 'secret'],
		['AuthorizationHeaderMalformed', 'region'],
		['PermanentRedirect', 'region'],
		['NoSuchBucket', 'bucket'],
		['request_failed', 'network'],
		['NotImplemented', 'unsupported'],
		['SlowDown', null],
		['constructor', null],
		['', null]
	])('S14-UI-1 explains the S3 code %s as %s', (code, cause) => {
		expect(probeCause(code)).toBe(cause);
	});
});

describe('repoPlace', () => {
	const repo = (target: Repo['target'], storage: Repo['storage']) => ({ target, storage }) as Repo;

	it.each([
		['hub', 'disk', 'hub_disk'],
		['hub', 'bucket', 'hub_bucket'],
		['bucket', 'bucket', 'own_bucket'],
		['sftp', 'sftp', 'own_server']
	] as const)('S14-UI-1 S19-UI-1 %s target on %s is %s', (target, storage, want) => {
		expect(repoPlace(repo(target, storage))).toBe(want);
	});
});

describe('movePercent', () => {
	it.each([
		['half done', 50, 100, 50],
		['rounds down to a whole percent', 1, 3, 33],
		['nothing to copy reads 0', 0, 0, 0],
		['more than the total stops at 100', 120, 100, 100]
	])('S14-UI-1 %s', (_, done, total, want) => {
		expect(movePercent(done, total)).toBe(want);
	});
});

describe('pendingPhase', () => {
	const target = (state: string, effective: number | null) =>
		({ state, effective_ms: effective }) as Target;

	it.each([
		['a proposal waits for the hub admin', target('proposed', null), 5_000, 'proposed'],
		['an approval before its time waits', target('approved', 9_000), 5_000, 'approved'],
		[
			'an approval past its time is applied at the next run',
			target('approved', 4_000),
			5_000,
			'due'
		]
	] as const)('S14-UI-1 %s', (_, tg, now, want) => {
		expect(pendingPhase(tg, now)).toBe(want);
	});
});

describe('awaitingApproval', () => {
	const target = (state: string, effective: number | null) =>
		({ state, effective_ms: effective }) as Target;

	it.each([
		['nothing before the list loads', undefined, 0],
		['nothing in an empty list', [], 0],
		[
			'only the proposals, not the approved changes',
			[target('proposed', null), target('approved', 9_000), target('proposed', null)],
			2
		]
	] as const)('S14-UI-1 the admin menu counts %s', (_, list, want) => {
		expect(awaitingApproval(list)).toBe(want);
	});
});

describe('deletionIsFinal', () => {
	it('S14-UI-1 warns about every bucket that is not known to keep versions', () => {
		expect(deletionIsFinal({ kind: 'bucket', versioning: 'Enabled' })).toBe(false);
		for (const versioning of ['', 'Suspended', 'Unknown'])
			expect(deletionIsFinal({ kind: 'bucket', versioning })).toBe(true);
		expect(deletionIsFinal({ kind: 'hub', versioning: '' })).toBe(false);
	});
});

describe('versioningKey', () => {
	it('S14-UI-1 names the versioning state a bucket reports', () => {
		expect(versioningKey('Enabled')).toBe('on');
		expect(versioningKey('Suspended')).toBe('suspended');
		expect(versioningKey('')).toBe('off');
		expect(versioningKey('Unknown')).toBe('unknown');
	});
});
