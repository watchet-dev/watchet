import { describe, expect, it } from 'vitest';
import { reconcile } from './reconcile.js';

describe('reconcile', () => {
	it('keeps the target and its unchanged parts, patching only what changed', () => {
		const keep = { id: 'a', n: 1 };
		const target = { items: [keep, { id: 'b', n: 2 }], total: 2 };
		const out = reconcile(target, {
			items: [
				{ id: 'a', n: 1 },
				{ id: 'b', n: 3 }
			],
			total: 2
		});
		expect(out).toBe(target);
		expect(out.items[0]).toBe(keep);
		expect(out).toEqual({
			items: [
				{ id: 'a', n: 1 },
				{ id: 'b', n: 3 }
			],
			total: 2
		});
	});

	it('removes keys and array items the source no longer has', () => {
		const target: Record<string, unknown> = { a: 1, b: 2, list: [1, 2, 3] };
		expect(reconcile(target, { a: 1, list: [1] })).toEqual({ a: 1, list: [1] });
	});

	it('adds new keys and items', () => {
		const target: Record<string, unknown> = { list: [1] };
		expect(reconcile(target, { list: [1, 2], x: null })).toEqual({ list: [1, 2], x: null });
	});

	it.each([
		['object to array', { a: 1 }, [1]],
		['array to object', [1], { a: 1 }],
		['object to null', { a: 1 }, null],
		['undefined to object', undefined, { a: 1 }],
		['number to string', 1, 'x']
	])('returns the source when the shape changes: %s', (_name, target, source) => {
		expect(reconcile(target, source)).toBe(source);
	});

	it('replaces a nested value whose shape changed', () => {
		const target: Record<string, unknown> = { v: { a: 1 } };
		expect(reconcile(target, { v: [1] })).toEqual({ v: [1] });
	});

	it('returns the source for non-plain objects', () => {
		const target = new Map([['a', 1]]);
		const source = new Map([['a', 2]]);
		expect(reconcile(target, source)).toBe(source);
	});
});
