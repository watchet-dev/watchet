import { describe, expect, it } from 'vitest';
import type { Repo } from '#lib/api/types/backups.js';
import { groupByServer } from './data.js';

const repo = (id: string, frozen: boolean): Repo =>
	({
		id,
		server_id: 's1',
		server_name: 'web-1',
		server_live: true,
		frozen,
		archived_ms: frozen ? 1 : null
	}) as Repo;

describe('groupByServer', () => {
	it('S14-UI-1 a frozen repository does not replace the active one of its server', () => {
		const groups = groupByServer({
			servers: [{ id: 's1', name: 'web-1' }],
			jobs: [],
			repos: [repo('active', false), repo('old', true)]
		});
		const live = groups.find((g) => g.live);
		const frozen = groups.find((g) => !g.live);
		expect(live?.repo?.id).toBe('active');
		expect(frozen?.repo?.id).toBe('old');
	});

	it('S14-UI-1 the order of the repositories does not matter', () => {
		const groups = groupByServer({
			servers: [{ id: 's1', name: 'web-1' }],
			jobs: [],
			repos: [repo('old', true), repo('active', false)]
		});
		expect(groups.find((g) => g.live)?.repo?.id).toBe('active');
	});
});
