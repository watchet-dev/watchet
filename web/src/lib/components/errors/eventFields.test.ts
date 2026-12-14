import { describe, expect, it } from 'vitest';
import { extraRows } from './eventFields.js';

describe('extraRows', () => {
	it('shows strings as they are and other values as JSON', () => {
		expect(extraRows({ order: 'A-17', count: 3, flags: { vip: true }, none: null })).toEqual([
			['order', 'A-17'],
			['count', '3'],
			['flags', '{"vip":true}'],
			['none', 'null']
		]);
		expect(extraRows(undefined)).toEqual([]);
	});
});
