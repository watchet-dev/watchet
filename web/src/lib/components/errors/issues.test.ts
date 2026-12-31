import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Issue } from '#lib/api/types/errors.js';
import { IssueList } from './issues.svelte.js';

const issue = (id: string): Issue => ({
	id,
	project_id: 'p1',
	title: id,
	culprit: '',
	level: 'error',
	platform: 'php',
	status: 'unresolved',
	first_seen_ms: 1,
	last_seen_ms: 1,
	event_count: 1,
	user_count: 0,
	environments: [],
	first_release: '',
	last_release: '',
	last_env: '',
	last_received_ms: 1,
	resolved_ms: null,
	resolved_in_release: null,
	ignored_until_ms: null,
	ignore_until_count: null,
	regressed_ms: null,
	regression_count: 0
});

/** A hub that pages through `ids` two at a time; the cursor is the last id of the page before. */
class Hub {
	/** Later pages wait for this. */
	hold: Promise<void> | null = null;
	constructor(public ids: string[]) {}
	fetch = vi.fn(async (url: string | URL) => {
		const cursor = new URL(url, 'http://hub.test').searchParams.get('cursor');
		if (cursor) await this.hold;
		const from = cursor ? this.ids.indexOf(cursor) + 1 : 0;
		const page = this.ids.slice(from, from + 2);
		const next = from + 2 < this.ids.length ? page[1] : null;
		return new Response(JSON.stringify({ items: page.map(issue), next_cursor: next }));
	});
}

const shown = (l: IssueList) => l.rows.map((i) => i.id);

async function open(hub: Hub) {
	vi.stubGlobal('fetch', hub.fetch);
	vi.stubGlobal('document', { visibilityState: 'hidden' }); // no polling timer
	const list = new IssueList('/w/acme/errors', { status: 'unresolved' });
	await list.res.refresh();
	return list;
}

afterEach(() => vi.unstubAllGlobals());

describe('IssueList', () => {
	it('S4-API-8 loads every issue after "N new issues, show"', async () => {
		const hub = new Hub(['c', 'd', 'e', 'f', 'g']);
		const list = await open(hub);
		await list.more();
		expect(shown(list)).toEqual(['c', 'd', 'e', 'f']);

		hub.ids = ['a', 'b', ...hub.ids];
		await list.res.refresh();
		expect(list.newCount).toBe(2);
		list.show();
		expect(shown(list)).toEqual(['a', 'b']);
		await list.more();
		await list.more();
		await list.more();
		expect(shown(list)).toEqual(['a', 'b', 'c', 'd', 'e', 'f', 'g']);
	});

	it('S4-API-8 drops a page that arrives after the rows were replaced', async () => {
		const hub = new Hub(['c', 'd', 'e', 'f']);
		const list = await open(hub);
		let answer = () => {};
		hub.hold = new Promise((resolve) => (answer = resolve));
		const late = list.more();
		hub.ids = ['a', 'b', ...hub.ids];
		await list.res.refresh();
		list.show();
		answer();
		await late;
		expect(shown(list)).toEqual(['a', 'b']);
		await list.more();
		await list.more();
		expect(shown(list)).toEqual(['a', 'b', 'c', 'd', 'e', 'f']);
	});
});
