import { describe, expect, it } from 'vitest';
import { byIds } from './batch.js';

describe('byIds', () => {
	it.each([
		{ count: 0, calls: [] },
		{ count: 1, calls: [1] },
		{ count: 50, calls: [50] },
		{ count: 51, calls: [50, 1] },
		{ count: 120, calls: [50, 50, 20] }
	])('asks for $count ids in parts of at most 50: $calls', async ({ count, calls }) => {
		const ids = Array.from({ length: count }, (_, i) => `id${i}`);
		const seen: number[] = [];
		const out = await byIds(ids, (part) => {
			seen.push(part.length);
			return Promise.resolve(Object.fromEntries(part.map((id) => [id, id.toUpperCase()])));
		});
		expect(seen).toEqual(calls);
		expect(Object.keys(out)).toHaveLength(count);
		if (count) expect(out[`id${count - 1}`]).toBe(`ID${count - 1}`);
	});
});
