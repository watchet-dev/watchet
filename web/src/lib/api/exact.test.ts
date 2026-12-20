import { describe, expect, it } from 'vitest';
import { parseExact } from './exact.js';

describe('parseExact', () => {
	it('S4-NRM-1 keeps the digits of integers past 2^53', () => {
		const text =
			'{"order":9007199254740993,"nested":[-12345678901234567890],"ratio":1.5,"count":42,"id":"9007199254740993"}';
		const value = parseExact(text) as { ratio: number; count: number; id: string };
		expect(JSON.stringify(value)).toBe(text);
		expect(value.ratio).toBe(1.5);
		expect(value.count).toBe(42);
		expect(value.id).toBe('9007199254740993');
	});

	it('S4-NRM-1 shows an exact integer the same way as a number', () => {
		const value = parseExact('{"order":9007199254740993}') as { order: unknown };
		expect(JSON.stringify(value.order)).toBe('9007199254740993');
	});
});
