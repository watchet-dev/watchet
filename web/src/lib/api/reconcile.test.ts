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

	const item = (id: string, name = id) => ({ id, name });

	it('moves an object to its new place in a reordered list', () => {
		const [a, b, c] = [item('a'), item('b'), item('c')];
		const target = [a, b, c];
		const out = reconcile(target, [item('c', 'down'), item('a'), item('b')]);
		expect(out).toBe(target);
		expect(out[0]).toBe(c);
		expect(out[1]).toBe(a);
		expect(out[2]).toBe(b);
		expect(a).toEqual(item('a'));
		expect(c).toEqual(item('c', 'down'));
	});

	it('leaves an object that left the list as it was', () => {
		const [a, b, c] = [item('a'), item('b'), item('c')];
		const out = reconcile([a, b, c], [item('b'), item('c')]);
		expect(a).toEqual(item('a'));
		expect(out[0]).toBe(b);
		expect(out[1]).toBe(c);
		expect(out).toHaveLength(2);
	});

	it('does not turn an object into one inserted before it', () => {
		const [a, b] = [item('a'), item('b')];
		const out = reconcile([a, b], [item('new'), item('a'), item('b')]);
		expect(out).toEqual([item('new'), item('a'), item('b')]);
		expect(out[1]).toBe(a);
		expect(out[2]).toBe(b);
	});

	it('tells members apart by their user', () => {
		const member = (id: string, role: string) => ({ user: { id }, role });
		const [ann, bob] = [member('ann', 'observer'), member('bob', 'developer')];
		const out = reconcile([ann, bob], [member('bob', 'observer')]);
		expect(out[0]).toBe(bob);
		expect(bob).toEqual(member('bob', 'observer'));
		expect(ann).toEqual(member('ann', 'observer'));
	});

	it('replaces list items that have no id instead of rewriting them', () => {
		const first = { name: 'api', state: 'running' };
		const out = reconcile([first], [{ name: 'db', state: 'exited' }]);
		expect(out).toEqual([{ name: 'db', state: 'exited' }]);
		expect(first).toEqual({ name: 'api', state: 'running' });
	});

	it('replaces a nested object that is another one now', () => {
		const old = item('a');
		const target: { current: ReturnType<typeof item> } = { current: old };
		expect(reconcile(target, { current: item('b') })).toEqual({ current: item('b') });
		expect(old).toEqual(item('a'));
	});

	it('keeps items with a repeated id apart', () => {
		const out = reconcile([item('a')], [item('a', 'one'), item('a', 'two')]);
		expect(out).toEqual([item('a', 'one'), item('a', 'two')]);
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
