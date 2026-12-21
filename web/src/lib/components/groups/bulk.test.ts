import { describe, expect, it } from 'vitest';
import { ApiError } from '#lib/api/http.js';
import type { BulkResult } from '#lib/api/types/groups.js';
import { chunk, runChunks, summarize } from './bulk.js';

const ids = (n: number) => Array.from({ length: n }, (_, i) => `id${i}`);
const ok = (id: string): BulkResult => ({ id, ok: true });

describe('chunk', () => {
	it('S17-UI-3 splits ids into parts of at most 100', () => {
		expect(chunk(ids(250)).map((c) => c.length)).toEqual([100, 100, 50]);
		expect(chunk([])).toEqual([]);
	});
});

describe('runChunks', () => {
	it('S17-UI-3 sends the parts one after another and merges the results in order', async () => {
		const sent: number[] = [];
		let running = 0;
		const res = await runChunks(ids(230), async (part) => {
			running++;
			expect(running).toBe(1);
			sent.push(part.length);
			await Promise.resolve();
			running--;
			return part.map(ok);
		});
		expect(sent).toEqual([100, 100, 30]);
		expect(res.map((r) => r.id)).toEqual(ids(230));
	});

	it('S17-UI-3 marks the rest failed when a part is refused, keeping the finished parts', async () => {
		let n = 0;
		const res = await runChunks(ids(250), (part) =>
			++n === 2
				? Promise.reject(new ApiError(429, 'rate_limited', 'slow down'))
				: Promise.resolve(part.map(ok))
		);
		expect(res).toHaveLength(250);
		expect(res.filter((r) => r.ok)).toHaveLength(100);
		expect(res[100]).toEqual({
			id: 'id100',
			ok: false,
			error: { code: 'rate_limited', message: 'slow down' }
		});
		expect(res[249].error?.code).toBe('rate_limited');
	});

	it('S17-UI-3 reports a network failure as an item error', async () => {
		const res = await runChunks(['a'], () => Promise.reject(new Error('boom')));
		expect(res[0].error?.code).toBe('internal');
	});
});

describe('summarize', () => {
	it('S17-UI-3 counts the updated items and lists the failed ones with their codes', () => {
		const s = summarize([
			ok('a'),
			{ id: 'b', ok: false, error: { code: 'not_found', message: 'x' } },
			ok('c')
		]);
		expect(s.ok).toBe(2);
		expect(s.failed).toEqual([{ id: 'b', code: 'not_found', message: 'x' }]);
	});

	it('S17-UI-3 gives a failure without an error a generic code', () => {
		expect(summarize([{ id: 'a', ok: false }]).failed[0].code).toBe('internal');
	});
});
