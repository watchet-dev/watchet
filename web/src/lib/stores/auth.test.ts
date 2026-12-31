import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Me } from '#lib/api/types/core.js';
import { auth } from './auth.svelte.js';

const goto = vi.hoisted(() => vi.fn(() => Promise.resolve()));
vi.mock('$app/navigation', () => ({ goto }));

const me = (name = 'Ann') => ({ user: { name, lang: 'en' }, memberships: [] }) as unknown as Me;

const json = (status: number, body: unknown) =>
	new Response(JSON.stringify(body), {
		status,
		headers: { 'content-type': 'application/json' }
	});
const refused = () => Promise.reject(new TypeError('Failed to fetch'));

/** Answers the requests in order. */
const answers = (...list: (() => Response | Promise<Response>)[]) => {
	const fetch = vi.fn(() => Promise.resolve((list.shift() ?? refused)()));
	vi.stubGlobal('fetch', fetch);
	return fetch;
};

beforeEach(() => {
	vi.useFakeTimers();
	vi.stubGlobal('location', { pathname: '/w/acme/sites', search: '?q=1' });
	auth.me = null;
	auth.ready = false;
	auth.error = null;
	goto.mockClear();
});
afterEach(() => {
	vi.clearAllTimers();
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

describe('load', () => {
	it.each([
		['the network fails', refused],
		['the hub answers 500', () => json(500, { code: 'internal' })],
		['the answer is cut off', () => new Response('{"user":')]
	])('S0-APP-1 keeps the user when %s, and asks again', async (_name, failure) => {
		auth.me = me();
		answers(failure, () => json(200, me('Ann B.')));
		await auth.load();
		expect(auth.me?.user.name).toBe('Ann');
		expect(auth.error).toMatchObject({ code: expect.any(String) as string });
		expect(goto).not.toHaveBeenCalled();
		await vi.advanceTimersByTimeAsync(15_000);
		expect(auth.me?.user.name).toBe('Ann B.');
		expect(auth.error).toBeNull();
	});

	it('S0-APP-1 does not take a first load without an answer for signed out', async () => {
		answers(refused);
		await auth.load();
		expect(auth).toMatchObject({ me: null, ready: false });
		expect(auth.error).not.toBeNull();
	});

	it('S0-APP-1 forgets the user on a 401', async () => {
		auth.me = me();
		answers(() => json(401, { code: 'unauthenticated' }));
		await auth.load();
		expect(auth).toMatchObject({ me: null, ready: true, error: null });
		expect(goto).toHaveBeenCalledWith('/login?next=%2Fw%2Facme%2Fsites%3Fq%3D1');
	});
});

describe('answers that come late', () => {
	/** A request whose answer the test gives when it wants. */
	const held = () => {
		let answer!: (r: Response) => void;
		const response = new Promise<Response>((resolve) => (answer = resolve));
		return { response: () => response, answer };
	};

	it('S0-APP-4 S0-APP-1 leaves someone who just signed in alone when an older request answers 401', async () => {
		const old = held();
		answers(old.response, () => json(200, me()));
		const read = auth.load();
		await auth.login('ann@example.com', 'x');
		old.answer(json(401, { code: 'unauthenticated' }));
		await read;
		expect(auth.me?.user.name).toBe('Ann');
		expect(goto).not.toHaveBeenCalled();
	});

	it('S0-APP-4 drops a /me that a newer one overtook', async () => {
		const old = held();
		answers(old.response, () => json(200, me('New')));
		const read = auth.load();
		await auth.load();
		old.answer(json(200, me('Old')));
		await read;
		expect(auth.me?.user.name).toBe('New');
	});

	it('S0-APP-4 reads /me again when the account was saved meanwhile', async () => {
		auth.me = me();
		const old = held();
		answers(
			old.response,
			() => json(200, me('Saved').user),
			() => json(200, me('Saved'))
		);
		const read = auth.load();
		await auth.updateAccount({ name: 'Saved' });
		old.answer(json(200, me('Ann')));
		await read;
		expect(auth.me?.user.name).toBe('Saved');
	});
});

describe('logout', () => {
	it.each([
		['the network fails', refused, 0],
		['the hub answers 503', () => json(503, { code: 'busy' }), 503]
	])('S0-APP-2 stays signed in when %s', async (_name, failure, status) => {
		auth.me = me();
		answers(failure);
		await expect(auth.logout()).rejects.toMatchObject({ status });
		expect(auth.me).not.toBeNull();
		expect(auth.leaving).toBe(false);
		expect(goto).not.toHaveBeenCalled();
	});

	it.each([
		['the hub ended the session', () => new Response(null, { status: 204 })],
		['the session was already gone', () => json(401, { code: 'unauthenticated' })]
	])('S0-APP-2 signs out when %s, without the page as the next target', async (_name, answer) => {
		auth.me = me();
		answers(answer);
		await auth.logout();
		expect(auth.me).toBeNull();
		expect(goto.mock.calls).toEqual([['/login']]);
	});
});
