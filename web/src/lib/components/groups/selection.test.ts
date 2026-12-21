import { describe, expect, it } from 'vitest';
import { boxState, prune, setMany, toggleOne } from './selection.js';

describe('selection', () => {
	it('S17-UI-3 shows none, some or all for a box', () => {
		const sel = new Set(['a', 'b']);
		expect(boxState(sel, ['a', 'b'])).toBe('all');
		expect(boxState(sel, ['a', 'c'])).toBe('some');
		expect(boxState(sel, ['c', 'd'])).toBe('none');
		expect(boxState(sel, [])).toBe('none');
	});

	it('S17-UI-3 selects and clears many ids without touching the others', () => {
		const on = setMany(new Set(['x']), ['a', 'b'], true);
		expect([...on].sort()).toEqual(['a', 'b', 'x']);
		expect([...setMany(on, ['a', 'b'], false)]).toEqual(['x']);
	});

	it('S17-UI-3 toggles one id and leaves the old set alone', () => {
		const a = new Set(['a']);
		expect([...toggleOne(a, 'b')].sort()).toEqual(['a', 'b']);
		expect([...toggleOne(a, 'a')]).toEqual([]);
		expect([...a]).toEqual(['a']);
	});

	it('S17-UI-3 keeps only the ids still present after a refresh', () => {
		const sel = new Set(['a', 'b']);
		expect([...prune(sel, ['b', 'c'])]).toEqual(['b']);
		expect(prune(sel, ['a', 'b', 'c'])).toBe(sel);
	});
});
