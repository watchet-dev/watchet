import { describe, expect, it } from 'vitest';
import { landingSlug } from './landing.js';

const of = (...slugs: string[]) => slugs.map((slug) => ({ workspace: { slug } }));

describe('landingSlug', () => {
	it.each([
		[
			'S6-INV-3 lands in the workspace the hub named when the slug was left empty',
			of('acme'),
			of('acme', 'ws-a1b2c3'),
			'',
			'ws-a1b2c3'
		],
		[
			'S6-INV-3 lands in the stored slug, not the typed one',
			of('acme'),
			of('acme', 'shop'),
			'Shop',
			'shop'
		],
		['S6-INV-3 a new account lands in its only workspace', of(), of('ws-a1b2c3'), '', 'ws-a1b2c3'],
		[
			'S6-INV-3 a repeated accept falls back to the typed slug',
			of('acme', 'shop'),
			of('acme', 'shop'),
			'shop',
			'shop'
		],
		['S6-INV-3 nothing new and nothing typed goes home', of('acme'), of('acme'), '', '']
	])('%s', (_name, before, after, submitted, want) => {
		expect(landingSlug(before, after, submitted)).toBe(want);
	});
});
