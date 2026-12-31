import { afterEach, describe, expect, it, vi } from 'vitest';
import { Paged } from './paged.svelte.js';

type Row = { id: number };
type Call = { url: string; ok: (ids: number[], next?: string) => void; fail: () => void };
const rows = (...ids: number[]): Row[] => ids.map((id) => ({ id }));
const id = (r: Row) => r.id;
const settled = () => new Promise((r) => setTimeout(r));

/** A list whose requests end when the test says so. */
function fake(whole = false, path = () => '/list') {
	const calls: Call[] = [];
	vi.stubGlobal('fetch', (url: string, init: RequestInit) => {
		return new Promise<Response>((resolve, reject) => {
			init.signal?.addEventListener('abort', () =>
				reject(new DOMException('aborted', 'AbortError'))
			);
			calls.push({
				url: url.replace('/api/watchet', ''),
				ok: (ids, next) =>
					resolve(new Response(JSON.stringify({ items: rows(...ids), next_cursor: next ?? null }))),
				fail: () => reject(new TypeError('Failed to fetch'))
			});
		});
	});
	return { calls, list: new Paged<Row>(path, 2, whole) };
}

/** The list with the pages [5, 4] and [3, 2] loaded and more to come. */
async function twoPages(whole: boolean, path?: () => string) {
	const f = fake(whole, path);
	void f.list.reload();
	f.calls[0].ok([5, 4], 'c4');
	await settled();
	void f.list.loadMore();
	f.calls[1].ok([3, 2], 'c2');
	await settled();
	expect(f.list.items).toEqual(rows(5, 4, 3, 2));
	f.calls.length = 0;
	return f;
}

describe('Paged', () => {
	afterEach(() => vi.unstubAllGlobals());

	it('S0-APP-5 drops a row that left the list although older rows are still in it', async () => {
		const { calls, list } = fake();
		void list.reload();
		calls[0].ok([3, 2, 1]);
		await settled();
		void list.refresh(id);
		await settled();
		calls[1].ok([3, 2]);
		await settled();
		expect(list.items).toEqual(rows(3, 2));
		expect(list.more).toBe(false);
	});

	it('S0-APP-5 reads every loaded page again when its rows can leave the list', async () => {
		const { calls, list } = await twoPages(true);
		void list.refresh(id);
		await settled();
		calls[0].ok([6, 5], 'c5');
		await settled();
		calls[1].ok([2, 1], 'c1');
		await settled();
		expect(calls.map((c) => c.url)).toEqual(['/list?limit=2', '/list?limit=2&cursor=c5']);
		expect(list.items).toEqual(rows(6, 5, 2, 1));
		void list.loadMore();
		expect(calls[2].url).toBe('/list?limit=2&cursor=c1');
	});

	it('keeps the older pages of a history with one request', async () => {
		const { calls, list } = await twoPages(false);
		void list.refresh(id);
		await settled();
		calls[0].ok([6, 5], 'c5');
		await settled();
		expect(calls).toHaveLength(1);
		expect(list.items).toEqual(rows(6, 5, 4, 3, 2));
	});

	it('S0-APP-5 lets "Show more" finish before a refresh', async () => {
		const { calls, list } = await twoPages(true);
		void list.loadMore();
		void list.refresh(id);
		await settled();
		expect(calls).toHaveLength(1);
		calls[0].ok([1]);
		await settled();
		expect(list.items).toEqual(rows(5, 4, 3, 2, 1));
		calls[1].ok([5, 4], 'c4');
		await settled();
		calls[2].ok([3, 2], 'c2');
		await settled();
		calls[3].ok([1]);
		await settled();
		expect(list.items).toEqual(rows(5, 4, 3, 2, 1));
		expect(list.more).toBe(false);
	});

	it('S0-APP-5 shows no rows of the old filter when the new one cannot be read', async () => {
		let state = 'open';
		const { calls, list } = await twoPages(true, () => `/list?state=${state}`);
		state = 'resolved';
		void list.restart();
		expect(list.stale).toBe(true);
		calls[0].fail();
		await settled();
		expect(list).toMatchObject({ items: [], more: false, stale: false, loading: false });
		expect(list.error?.isNetwork).toBe(true);
		void list.retry();
		expect(calls[1].url).toBe('/list?state=resolved&limit=2');
		calls[1].ok([9]);
		await settled();
		expect(list).toMatchObject({ items: rows(9), error: null });
	});

	it('S0-APP-5 ignores the answer for a filter that was changed again', async () => {
		let state = 'open';
		const { calls, list } = await twoPages(true, () => `/list?state=${state}`);
		state = 'resolved';
		void list.restart();
		state = 'all';
		void list.restart();
		calls[1].ok([9, 8]);
		calls[0].ok([7]);
		await settled();
		expect(list.items).toEqual(rows(9, 8));
	});

	it('S0-APP-5 keeps the rows when "Show more" fails, and repeats it', async () => {
		const { calls, list } = await twoPages(false);
		void list.loadMore();
		calls[0].fail();
		await settled();
		expect(list.items).toEqual(rows(5, 4, 3, 2));
		expect(list.error?.isNetwork).toBe(true);
		void list.retry();
		expect(calls[1].url).toBe('/list?limit=2&cursor=c2');
	});
});
