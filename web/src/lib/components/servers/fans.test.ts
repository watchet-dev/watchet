import { describe, expect, it } from 'vitest';
import type { FanSeries } from '#lib/api/types/servers.js';
import { fanLines, visibleFans } from './fans.js';

const fan = (...avg: (number | null)[]) => ({ avg, max: avg });

describe('fan chart', () => {
	it('S25-FAN-5 puts the fans that turned before the empty headers', () => {
		const fans: FanSeries['fans'] = {
			'board fan1': fan(0, 0),
			'board fan10': fan(900, 950),
			'board fan2': fan(null, 1200),
			'board fan3': fan(null, 0)
		};
		const lines = fanLines(fans);
		expect(lines.map((l) => l.name)).toEqual([
			'board fan2',
			'board fan10',
			'board fan1',
			'board fan3'
		]);
		expect(visibleFans(lines)).toBe(2);
	});

	it('S25-FAN-5 shows at most five lines, and one when every fan stands still', () => {
		const many = Object.fromEntries(Array.from({ length: 7 }, (_, i) => [`f${i}`, fan(500)]));
		expect(visibleFans(fanLines(many))).toBe(5);
		expect(visibleFans(fanLines({ pwmfan: fan(0, 0) }))).toBe(1);
	});
});
