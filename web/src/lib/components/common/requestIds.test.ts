import { describe, expect, it } from 'vitest';
import { requestIds } from './requestIds.js';

describe('requestIds', () => {
	it('S20-API-3 keeps the id of a repeated send and changes it with the draft', () => {
		const ridOf = requestIds();
		const first = ridOf({ minutes: 30 });
		expect(first).toMatch(/^[A-Za-z0-9._-]{1,64}$/);
		expect(ridOf({ minutes: 30 })).toBe(first);
		expect(ridOf({ minutes: 120 })).not.toBe(first);
	});
});
