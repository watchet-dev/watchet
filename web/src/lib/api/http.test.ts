import { afterEach, describe, expect, it, vi } from 'vitest';
import { all, api, setTotpRequiredHandler } from './http.js';

describe('totp_required', () => {
	afterEach(() => vi.unstubAllGlobals());

	const answer = (code: string) =>
		vi.stubGlobal('fetch', () =>
			Promise.resolve(
				new Response(JSON.stringify({ code, message: 'x' }), {
					status: 403,
					headers: { 'content-type': 'application/json' }
				})
			)
		);

	it.each([
		{ code: 'totp_required', calls: 1 },
		{ code: 'forbidden', calls: 0 }
	])('S18-WS-2 a 403 $code calls the handler $calls times', async ({ code, calls }) => {
		const handler = vi.fn();
		setTotpRequiredHandler(handler);
		answer(code);
		await expect(api.get('/w/acme/sites')).rejects.toMatchObject({ status: 403, code });
		expect(handler).toHaveBeenCalledTimes(calls);
	});
});

describe('an answer whose body cannot be read', () => {
	afterEach(() => vi.unstubAllGlobals());

	/** A body that sends `start` and then breaks, or waits for the abort of the request. */
	const cut = (start: string, signal?: AbortSignal | null) =>
		new ReadableStream({
			start(c) {
				c.enqueue(new TextEncoder().encode(start));
				if (!signal) c.error(new TypeError('terminated'));
				signal?.addEventListener('abort', () => c.error(signal.reason));
			}
		});

	it.each([
		['is cut off', () => new Response(cut('{"items":['))],
		['is a page of a proxy', () => new Response('<html>Sign in to the Wi-Fi</html>')],
		['is empty', () => new Response('')]
	])('S0-APP-3 is a network error when it %s', async (_name, answer) => {
		vi.stubGlobal('fetch', () => Promise.resolve(answer()));
		await expect(api.get('/w/acme/sites')).rejects.toMatchObject({ status: 0, code: 'network' });
		vi.stubGlobal('fetch', () => Promise.resolve(answer()));
		await expect(api.get('/w/acme/sites', { exact: true })).rejects.toMatchObject({ status: 0 });
	});

	it('S0-APP-3 stays an abort when the caller gave up in the middle of it', async () => {
		vi.stubGlobal('fetch', (_url: string, init: RequestInit) =>
			Promise.resolve(new Response(cut('{"items":[', init.signal)))
		);
		const ctrl = new AbortController();
		const answer = api.get('/w/acme/sites', { signal: ctrl.signal });
		setTimeout(() => ctrl.abort());
		await expect(answer).rejects.toMatchObject({ name: 'AbortError' });
	});

	it('S0-APP-3 keeps the status of a refusal', async () => {
		vi.stubGlobal('fetch', () => Promise.resolve(new Response('<html>', { status: 502 })));
		await expect(api.get('/w/acme/sites')).rejects.toMatchObject({ status: 502, code: 'internal' });
	});
});

describe('all', () => {
	afterEach(() => vi.unstubAllGlobals());

	const stub = (pages: Record<string, { items: number[]; next_cursor: string | null }>) => {
		const calls: { url: URL; signal: AbortSignal | null | undefined }[] = [];
		vi.stubGlobal('fetch', (url: string, init: RequestInit) => {
			const u = new URL(url, 'http://hub');
			calls.push({ url: u, signal: init.signal });
			return Promise.resolve(
				new Response(JSON.stringify(pages[u.searchParams.get('cursor') ?? 'start']), {
					headers: { 'content-type': 'application/json' }
				})
			);
		});
		return calls;
	};

	it.each([
		{ query: {}, limit: '50' },
		{ query: { limit: 20 }, limit: '20' }
	])('asks for pages of $limit items', async ({ query, limit }) => {
		const calls = stub({ start: { items: [1], next_cursor: null } });
		expect(await all<number>('/w/acme/sites', query)).toEqual([1]);
		expect(calls[0].url.searchParams.get('limit')).toBe(limit);
	});

	it('reads every page with the query and the signal', async () => {
		const calls = stub({
			start: { items: [1, 2], next_cursor: 'c2' },
			c2: { items: [3], next_cursor: null }
		});
		const signal = new AbortController().signal;
		expect(await all<number>('/w/acme/sites', { sort: 'name' }, signal)).toEqual([1, 2, 3]);
		expect(calls.map((c) => c.url.search)).toEqual([
			'?limit=50&sort=name',
			'?limit=50&sort=name&cursor=c2'
		]);
		expect(calls.every((c) => c.signal === signal)).toBe(true);
	});
});
