import { describe, expect, it } from 'vitest';
import { deriveSlug } from './slug.js';

// Cases mirror internal/hub/workspaces/slug.go, except that a too-short result is empty here
// (the person types a slug) where the hub picks a random one.
describe('deriveSlug', () => {
	it.each([
		['BT Founded', 'bt-founded'],
		['  Acme -- Ltd.  ', 'acme-ltd'],
		['Проект 42 ok', '42-ok'],
		['A', ''],
		['!!!', ''],
		['a'.repeat(39) + ' b', 'a'.repeat(39)],
		['a'.repeat(45), 'a'.repeat(40)],
		['S6 INV 3', 's6-inv-3']
	])('S6-INV-3 %j becomes %j', (name, want) => {
		expect(deriveSlug(name)).toBe(want);
	});
});
