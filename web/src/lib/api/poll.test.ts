import { describe, expect, it } from 'vitest';
import { ApiError } from './http.js';
import { poll } from './poll.svelte.js';

type Answer = { ok: (v: string[]) => void; fail: (e: unknown) => void };

/** A resource whose loads end when the test says so. */
function fake() {
	const loads: Answer[] = [];
	const res = poll(() => new Promise<string[]>((ok, fail) => loads.push({ ok, fail })));
	return { loads, res };
}

describe('Resource', () => {
	it('S0-APP-4 ignores an older answer that comes after a newer one', async () => {
		const { loads, res } = fake();
		const polled = res.refresh();
		const saved = res.refresh();
		loads[1].ok(['kept']);
		await saved;
		loads[0].ok(['kept', 'removed']);
		await polled;
		expect(res.data).toEqual(['kept']);
	});

	it('S0-APP-3 keeps the last data when a reload fails', async () => {
		const { loads, res } = fake();
		const first = res.refresh();
		loads[0].ok(['a']);
		await first;
		const second = res.refresh();
		loads[1].fail(new ApiError(0, 'network', 'Unreadable answer'));
		await second;
		expect(res.data).toEqual(['a']);
		expect(res.error?.isNetwork).toBe(true);
	});
});
