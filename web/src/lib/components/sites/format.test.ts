import { describe, expect, it } from 'vitest';
import { shortTime } from './format.js';

describe('shortTime', () => {
	// Intl may put a narrow no-break space before AM/PM.
	const plain = (s: string) => s.replace(/\s/g, ' ');

	it.each([
		['UTC', 'Dec 7, 02:05 PM'],
		['Asia/Tbilisi', 'Dec 7, 06:05 PM']
	])('shows the time in the given zone %s, like the tooltip next to it', (tz, want) => {
		expect(plain(shortTime(Date.UTC(2026, 11, 7, 14, 5), tz))).toBe(want);
	});
});
