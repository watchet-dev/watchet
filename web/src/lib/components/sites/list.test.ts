import { describe, expect, it } from 'vitest';
import type { SiteItem } from '#lib/api/types/sites.js';
import { filterSites } from './list.js';

const site = (name: string, url: string, tags: string[], host = '') =>
	({ id: name, name, url, host, tags, status: 'up' }) as SiteItem;

const items = [
	site('Shop', 'https://shop.example.com', ['prod', 'eu']),
	site('Blog', 'https://blog.example.com', ['staging']),
	site('Database', '', [], 'db.example.net')
];
const names = (xs: SiteItem[]) => xs.map((x) => x.name);

describe('filterSites', () => {
	it.each([
		['the name', 'shop', ['Shop']],
		['the URL', 'blog.example', ['Blog']],
		['a tag, ignoring case', 'STAG', ['Blog']],
		['the host (S11-API-2)', 'db.example.net', ['Database']]
	])('searches %s', (_name, q, want) => {
		expect(names(filterSites(items, 'all', q))).toEqual(want);
	});
});
