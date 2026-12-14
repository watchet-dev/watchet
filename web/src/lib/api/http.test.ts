import { afterEach, describe, expect, it, vi } from 'vitest';
import { all } from './http.js';

describe('all', () => {
	afterEach(() => vi.unstubAllGlobals());

	it.each([
		{ query: {}, limit: '200' },
		{ query: { limit: 100 }, limit: '100' }
	])('asks for pages of $limit items', async ({ query, limit }) => {
		const urls: string[] = [];
		vi.stubGlobal('fetch', (url: string) => {
			urls.push(url);
			return Promise.resolve(
				new Response(JSON.stringify({ items: [1], next_cursor: null }), {
					headers: { 'content-type': 'application/json' }
				})
			);
		});
		expect(await all<number>('/w/acme/sites', query)).toEqual([1]);
		expect(new URL(urls[0], 'http://hub').searchParams.get('limit')).toBe(limit);
	});
});
