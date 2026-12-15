import { describe, expect, it } from 'vitest';
import { auditQuery } from './audit.js';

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
