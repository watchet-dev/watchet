import { describe, expect, it } from 'vitest';
import { draftOfNum, numOfDraft, stepValue } from './stepper.js';

describe('stepValue', () => {
	it.each([
		{ v: 5, dir: 1, step: 1, min: undefined, max: undefined, want: 6 },
		{ v: 5, dir: -1, step: 1, min: undefined, max: undefined, want: 4 },
		{ v: 0.1, dir: 1, step: 0.2, min: undefined, max: undefined, want: 0.3 },
		{ v: 1.5, dir: 1, step: 1, min: undefined, max: undefined, want: 2.5 },
		{ v: 0, dir: -1, step: 1, min: 0, max: undefined, want: 0 },
		{ v: 60, dir: 1, step: 1, min: 5, max: 60, want: 60 },
		{ v: 2, dir: -1, step: 1, min: 5, max: 60, want: 5 },
		{ v: null, dir: 1, step: 1, min: undefined, max: undefined, want: 1 },
		{ v: null, dir: 1, step: 1, min: 5, max: 60, want: 5 },
		{ v: undefined, dir: -1, step: 100, min: 0, max: undefined, want: 0 },
		{ v: Number.NaN, dir: 1, step: 1, min: undefined, max: undefined, want: 1 }
	])('$v $dir×$step in [$min, $max] → $want', ({ v, dir, step, min, max, want }) => {
		expect(stepValue(v, dir as 1 | -1, step, min, max)).toBe(want);
	});
});

describe('numOfDraft and draftOfNum', () => {
	it.each([
		{ s: '', want: null },
		{ s: '  ', want: null },
		{ s: 'abc', want: null },
		{ s: '1.5', want: 1.5 },
		{ s: '0', want: 0 }
	])('numOfDraft($s) → $want', ({ s, want }) => {
		expect(numOfDraft(s)).toBe(want);
	});

	it.each([
		{ v: null, want: '' },
		{ v: undefined, want: '' },
		{ v: Number.NaN, want: '' },
		{ v: 0, want: '0' },
		{ v: 2.25, want: '2.25' }
	])('draftOfNum($v) → $want', ({ v, want }) => {
		expect(draftOfNum(v)).toBe(want);
	});
});
