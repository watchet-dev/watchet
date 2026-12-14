import { describe, expect, it } from 'vitest';
import { mergeHead } from './head.js';

type Row = { ts: number; v?: string };
const rows = (...ts: number[]): Row[] => ts.map((t) => ({ ts: t }));
const key = (r: Row) => r.ts;

describe('mergeHead', () => {
	it.each([
		['nothing loaded yet', rows(), rows(3, 2, 1), rows(3, 2, 1), false],
		[
			'new items on top keep the older pages',
			rows(5, 4, 3, 2, 1),
			rows(7, 6, 5),
			rows(7, 6, 5, 4, 3, 2, 1),
			true
		],
		['no new items', rows(5, 4, 3, 2, 1), rows(5, 4, 3), rows(5, 4, 3, 2, 1), true],
		[
			'a page that does not reach the loaded items restarts',
			rows(5, 4),
			rows(9, 8, 7),
			rows(9, 8, 7),
			false
		],
		['an empty page restarts', rows(2, 1), rows(), rows(), false]
	])('%s', (_name, loaded, fresh, items, joined) => {
		expect(mergeHead(loaded, fresh, key)).toEqual({ items, joined });
	});

	it('takes the fresh copy of an item the list already has', () => {
		const loaded = [
			{ ts: 2, v: 'old' },
			{ ts: 1, v: 'old' }
		];
		expect(mergeHead(loaded, [{ ts: 2, v: 'new' }], key)).toEqual({
			items: [
				{ ts: 2, v: 'new' },
				{ ts: 1, v: 'old' }
			],
			joined: true
		});
	});
});
