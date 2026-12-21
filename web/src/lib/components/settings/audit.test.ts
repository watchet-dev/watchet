import { describe, expect, it } from 'vitest';
import { auditQuery, telegramName } from './audit.js';

describe('auditQuery', () => {
	it('reads a workspace log from its route without a workspace filter', () => {
		expect(auditQuery('acme', { action: 'member.', workspace: 'other' }, 'c2')).toEqual({
			path: '/w/acme/audit',
			query: { action: 'member.', workspace: undefined, cursor: 'c2', limit: 50 }
		});
	});

	it('reads the hub log with the workspace filter', () => {
		expect(auditQuery(undefined, { action: '', workspace: 'acme' }, null)).toEqual({
			path: '/audit',
			query: { action: undefined, workspace: 'acme', cursor: null, limit: 50 }
		});
	});
});

describe('telegramName', () => {
	it.each([
		[{ by: 'Ivan Petrov (@ivan)', telegram_user_id: 42 }, 'Ivan Petrov (@ivan)'],
		[{ by: '' }, ''],
		[{ by: 42 }, ''],
		[{ fields: ['muted_until_ms'] }, '']
	])('S16-TG-7 names the presser of %j', (meta, want) => {
		expect(telegramName(meta)).toBe(want);
	});
});
