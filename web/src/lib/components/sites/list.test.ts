import { describe, expect, it } from 'vitest';
import type { SiteItem } from '#lib/api/types/sites.js';
import { filterSites } from './list.js';

const site = (name: string, url: string, tags: string[]) =>
	({ id: name, name, url, tags, status: 'up' }) as SiteItem;

const items = [
	site('Shop', 'https://shop.example.com', ['prod', 'eu']),
	site('Blog', 'https://blog.example.com', ['staging'])
];
const names = (xs: SiteItem[]) => xs.map((x) => x.name);

describe('filterSites', () => {
	it.each([
		['the name', 'shop', ['Shop']],
		['the URL', 'blog.example', ['Blog']],
		['a tag, ignoring case', 'STAG', ['Blog']]
	])('searches %s', (_name, q, want) => {
		expect(names(filterSites(items, 'all', q))).toEqual(want);
	});
});
