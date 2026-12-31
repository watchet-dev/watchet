import { describe, expect, it } from 'vitest';
import type { Issue } from '#lib/api/types/errors.js';
import { ignoreBody, ignoreInput, issueNotes } from './issueState.js';

const base: Issue = {
	id: 'i1',
	project_id: 'p1',
	title: 'Error: boom',
	culprit: '',
	level: 'error',
	platform: 'php',
	status: 'unresolved',
	first_seen_ms: 1,
	last_seen_ms: 2,
	event_count: 40,
	user_count: 1,
	environments: ['production'],
	first_release: '',
	last_release: '1.2.0',
	last_env: 'production',
	last_received_ms: 2,
	resolved_ms: null,
	resolved_in_release: null,
	ignored_until_ms: null,
	ignore_until_count: null,
	regressed_ms: null,
	regression_count: 0
};

describe('issueNotes', () => {
	it('has nothing to say about an open issue that never came back', () => {
		expect(issueNotes(base)).toEqual([]);
	});

	it('tells when a resolved issue was resolved and the release it waits for', () => {
		const i = {
			...base,
			status: 'resolved' as const,
			resolved_ms: 500,
			resolved_in_release: '1.2.0'
		};
		expect(issueNotes(i)).toEqual([{ kind: 'resolved', at: 500, release: '1.2.0' }]);
	});

	it('counts the events left before an ignored issue reopens, next to its end time', () => {
		const i = {
			...base,
			status: 'ignored' as const,
			ignored_until_ms: 9000,
			ignore_until_count: 140
		};
		expect(issueNotes(i)).toEqual([{ kind: 'ignored', until: 9000, left: 100 }]);
	});

	it('reads an ignore without conditions as forever', () => {
		const i = { ...base, status: 'ignored' as const };
		expect(issueNotes(i)).toEqual([{ kind: 'ignored', until: null, left: null }]);
	});

	it('keeps the date of the last regression in any status', () => {
		const i = { ...base, status: 'resolved' as const, resolved_ms: 800, regressed_ms: 700 };
		expect(issueNotes(i)).toEqual([
			{ kind: 'resolved', at: 800, release: null },
			{ kind: 'regressed', at: 700 }
		]);
	});
});

describe('ignoreBody', () => {
	it('turns days into seconds', () => {
		expect(ignoreBody({ duration: 3, unit: 'd', count: null })).toEqual({
			status: 'ignored',
			ignore_for_s: 3 * 86400
		});
	});

	it('sends a time and a count together', () => {
		expect(ignoreBody({ duration: 5, unit: 'h', count: 250 })).toEqual({
			status: 'ignored',
			ignore_for_s: 5 * 3600,
			ignore_count: 250
		});
	});

	it('refuses an empty form and values outside the hub limits', () => {
		expect(ignoreBody({ duration: null, unit: 'h', count: null })).toBeNull();
		expect(ignoreBody({ duration: 721, unit: 'h', count: null })).toBeNull();
		expect(ignoreBody({ duration: 31, unit: 'd', count: null })).toBeNull();
		expect(ignoreBody({ duration: 1.5, unit: 'h', count: null })).toBeNull();
		expect(ignoreBody({ duration: null, unit: 'h', count: 0 })).toBeNull();
		expect(ignoreBody({ duration: null, unit: 'h', count: 1_000_001 })).toBeNull();
	});
});

describe('ignoreInput', () => {
	const hour = 3_600_000;
	const ignored = (x: Partial<Issue>): Issue => ({ ...base, status: 'ignored', ...x });

	it.each([
		['an open issue', base, { duration: undefined, unit: 'h', count: undefined }],
		['no end', ignored({}), { duration: undefined, unit: 'h', count: undefined }],
		[
			'a part of an hour',
			ignored({ ignored_until_ms: 1.2 * hour }),
			{ duration: 2, unit: 'h', count: undefined }
		],
		[
			'two days',
			ignored({ ignored_until_ms: 48 * hour }),
			{ duration: 48, unit: 'h', count: undefined }
		],
		[
			'days and a part of one',
			ignored({ ignored_until_ms: 145 * hour }),
			{ duration: 145, unit: 'h', count: undefined }
		],
		[
			'a week just begun',
			ignored({ ignored_until_ms: 7 * 24 * hour - 60_000 }),
			{ duration: 7, unit: 'd', count: undefined }
		],
		[
			'30 days on a clock that is behind',
			ignored({ ignored_until_ms: 30 * 24 * hour + 5000 }),
			{ duration: 30, unit: 'd', count: undefined }
		],
		[
			'events',
			ignored({ ignore_until_count: 140 }),
			{ duration: undefined, unit: 'h', count: 100 }
		],
		[
			'both',
			ignored({ ignored_until_ms: hour, ignore_until_count: 41 }),
			{ duration: 1, unit: 'h', count: 1 }
		],
		[
			'a time that has passed',
			ignored({ ignored_until_ms: -hour }),
			{ duration: undefined, unit: 'h', count: undefined }
		]
	] as const)('fills the form with what is left: %s', (_, issue, want) => {
		expect(ignoreInput(issue, 0)).toEqual(want);
	});
});
