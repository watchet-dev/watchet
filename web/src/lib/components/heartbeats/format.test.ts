import { describe, expect, it } from 'vitest';
import { splitSpan, uptimePct } from './format.js';

describe('splitSpan', () => {
	it.each([
		[60, 1, 'm'],
		[900, 15, 'm'],
		[3600, 1, 'h'],
		[5400, 90, 'm'],
		[86_400, 1, 'd'],
		[90_000, 25, 'h'],
		[2_678_400, 31, 'd'],
		[90, 1.5, 'm']
	])('%i s → %s %s', (s, value, unit) => {
		expect(splitSpan(s)).toEqual({ value, unit });
	});
});

describe('uptimePct', () => {
	it.each([
		[null, '—'],
		[undefined, '—'],
		[100, '100.00'],
		[99.996, '99.99'],
		[0, '0.00']
	])('%s → %s', (v, want) => {
		expect(uptimePct(v)).toBe(want);
	});
});
