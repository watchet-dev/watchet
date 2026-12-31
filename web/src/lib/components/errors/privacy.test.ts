import { describe, expect, it } from 'vitest';
import type { AuditEntry } from '#lib/api/types/core.js';
import { collectPrivacy, privacyChanges, privacyQuery } from './privacy.js';

const entry = (id: number, target: string, meta: Record<string, unknown>): AuditEntry => ({
	id,
	ts_ms: id * 1000,
	actor: { kind: 'user', id: 'u1', name: 'Ann', email: 'ann@example.com' },
	token: null,
	ip: '',
	workspace: null,
	action: 'error_project.update',
	target: { type: 'error_project', id: target },
	meta
});

describe('privacyChanges', () => {
	it('keeps only privacy changes of the given project, with their old and new values', () => {
		const rows = privacyChanges(
			[
				entry(3, 'p1', {
					fields: ['name', 'ip_mode', 'keep_email'],
					ip_mode: { from: 'truncate', to: 'full' },
					keep_email: { from: false, to: true }
				}),
				entry(2, 'p1', { fields: ['rate_limit_per_min'] }),
				entry(1, 'p2', { fields: ['keep_extra'], keep_extra: { from: false, to: true } })
			],
			'p1'
		);
		expect(rows).toEqual([
			{
				id: 3,
				ts_ms: 3000,
				actor: { kind: 'user', id: 'u1', name: 'Ann', email: 'ann@example.com' },
				changes: [
					{ field: 'ip_mode', from: 'truncate', to: 'full' },
					{ field: 'keep_email', from: false, to: true }
				]
			}
		]);
	});

	it('skips a malformed change instead of failing', () => {
		expect(privacyChanges([entry(1, 'p1', { scrub_enabled: 'on' })], 'p1')).toEqual([]);
	});
});

describe('collectPrivacy', () => {
	const page = (n: number, next: string | null) => ({
		items: [
			entry(n, 'p1', { fields: ['keep_extra'], keep_extra: { from: false, to: true } }),
			entry(n + 100, 'p1', { fields: ['name'] })
		],
		next_cursor: next
	});

	it('reads pages until it has enough rows', async () => {
		const pages: Record<string, ReturnType<typeof page>> = {
			start: page(1, 'c2'),
			c2: page(2, 'c3'),
			c3: page(3, null)
		};
		const asked: (string | null)[] = [];
		const out = await collectPrivacy(
			(c) => {
				asked.push(c);
				return Promise.resolve(pages[c ?? 'start']);
			},
			'p1',
			null,
			2
		);
		expect(asked).toEqual([null, 'c2']);
		expect(out.rows.map((r) => r.id)).toEqual([1, 2]);
		expect(out.cursor).toBe('c3');
	});

	it('stops at the end of the log', async () => {
		const out = await collectPrivacy(() => Promise.resolve(page(1, null)), 'p1', null, 10);
		expect(out.rows).toHaveLength(1);
		expect(out.cursor).toBeNull();
	});
});

describe('privacyQuery', () => {
	it('S0-AUD-1 asks the log for project updates of this project only, 50 at a time', () => {
		expect(privacyQuery('p1', null)).toEqual({
			action: 'error_project.update',
			target: 'p1',
			limit: 50,
			cursor: null
		});
		expect(privacyQuery('p1', 'c2').cursor).toBe('c2');
	});
});
