import { describe, expect, it } from 'vitest';
import { isMuted } from './mute.js';

describe('isMuted', () => {
	it.each([
		['never muted', null, false],
		['muted until a later time', 2_000, true],
		['the mute ended', 500, false],
		['the mute ends now', 1_000, false]
	])('%s', (_name, until, want) => {
		expect(isMuted(until, 1_000)).toBe(want);
	});
});
