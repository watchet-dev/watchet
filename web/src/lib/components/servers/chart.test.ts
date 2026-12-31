import { describe, expect, it } from 'vitest';
import { axisWidth, lonePoints } from './chart.js';

describe('chart options', () => {
	it('finds the values with a gap on both sides, which a line cannot show', () => {
		expect(lonePoints([null, 5, null, 1, 2, null, 0])).toEqual([1, 6]);
		expect(lonePoints([7])).toEqual([0]);
		expect(lonePoints([1, 2, null, 3, 4])).toBeNull();
		expect(lonePoints([])).toBeNull();
	});

	it('gives the axis the room of its longest label', () => {
		expect(axisWidth(null)).toBe(56);
		expect(axisWidth(['0%', '100%'])).toBe(56);
		// 9 and 11 characters of 6.6px each, and the space up to the plot area.
		expect(axisWidth(['0 B', '834.3 MiB'])).toBeGreaterThanOrEqual(9 * 6.6 + 5);
		expect(axisWidth(['0 B/s', '834.3 KiB/s'])).toBeGreaterThanOrEqual(11 * 6.6 + 5);
	});
});
