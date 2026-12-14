import { describe, expect, it } from 'vitest';
import { budgetPct } from './summary.js';

describe('budgetPct', () => {
	it.each([
		['used and trash both count against the limit', 30, 20, 100, 50],
		['over the limit stops at 100', 90, 30, 100, 100],
		['no limit shows 0', 10, 5, 0, 0]
	])('S5-BUD-1 %s', (_, used, trash, limit, want) => {
		expect(budgetPct(used, trash, limit)).toBe(want);
	});
});
