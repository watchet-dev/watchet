import { describe, expect, it } from 'vitest';
import { failureLines } from './report.js';

const failed = (n: number) =>
	Array.from({ length: n }, (_, i) => ({ id: `id${i + 1}`, code: 'not_found', message: '' }));

describe('failureLines', () => {
	it('S17-UI-3 names each failed item with its reason', () => {
		expect(failureLines(failed(2), (id) => `Site ${id}`)).toEqual([
			'Site id1: not found',
			'Site id2: not found'
		]);
	});

	it('S17-UI-3 names the first ten and counts the rest', () => {
		const lines = failureLines(failed(12), (id) => id);
		expect(lines).toHaveLength(11);
		expect(lines[9]).toBe('id10: not found');
		expect(lines[10]).toBe('and 2 more');
	});
});
