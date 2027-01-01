import { describe, expect, it } from 'vitest';
import type { Summary } from '#lib/api/types/overview.js';
import { isEmptyWorkspace, unreadParts } from './summary.js';

const empty = {
	sites: { total: 0 },
	heartbeats: { total: 0 },
	ssl: { total: 0 },
	servers: { total: 0 },
	errors: { unresolved: 0 },
	backups: { jobs: 0 },
	usage: {}
};
const summary = (parts: object) => ({ ...empty, ...parts }) as unknown as Summary;

describe('isEmptyWorkspace', () => {
	it.each([
		['nothing is watched', {}, true],
		['it has a server', { servers: { total: 1 } }, false],
		['it has only a heartbeat', { heartbeats: { total: 1 } }, false],
		['it has only an error project', { usage: { error_projects: 1 } }, false],
		['its only certificate is switched off', { usage: { ssl_targets: 1 } }, false],
		['one part could not be read', { servers: null }, false],
		['no part could be read', { sites: null, servers: null, backups: null, ssl: null }, false]
	])('S0-APP-8 when %s: %j', (_name, parts, want) => {
		expect(isEmptyWorkspace(summary(parts))).toBe(want);
	});
});

describe('unreadParts', () => {
	it('S0-APP-8 names the parts the hub answered null for', () => {
		expect(unreadParts(summary({}))).toEqual([]);
		expect(unreadParts(summary({ servers: null, errors: null }))).toEqual(['servers', 'errors']);
	});
});
