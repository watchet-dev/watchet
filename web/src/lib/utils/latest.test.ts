import { describe, expect, it } from 'vitest';
import { latest } from './latest.js';

/** A send whose requests end when the test says so. */
function fake() {
	const sent: string[] = [];
	const settled: unknown[] = [];
	const ends: { ok: () => void; fail: (e: unknown) => void }[] = [];
	const save = latest<string>(
		(v) => {
			sent.push(v);
			return new Promise<void>((ok, fail) => ends.push({ ok, fail }));
		},
		(e) => settled.push(e)
	);
	const next = () => new Promise((r) => setTimeout(r));
	return { sent, settled, ends, save, next };
}

describe('latest', () => {
	it('sends one at a time and only the last of the values that came meanwhile', async () => {
		const f = fake();
		f.save('a');
		f.save('b');
		f.save('c');
		expect(f.sent).toEqual(['a']);
		f.ends[0].ok();
		await f.next();
		expect(f.sent).toEqual(['a', 'c']);
		expect(f.settled).toEqual([]);
		f.ends[1].ok();
		await f.next();
		expect(f.settled).toEqual([null]);
	});

	it('drops what waits after a failure, and works again', async () => {
		const f = fake();
		f.save('a');
		f.save('b');
		f.ends[0].fail('offline');
		await f.next();
		expect(f.sent).toEqual(['a']);
		expect(f.settled).toEqual(['offline']);
		f.save('c');
		expect(f.sent).toEqual(['a', 'c']);
		f.ends[1].ok();
		await f.next();
		expect(f.settled).toEqual(['offline', null]);
	});
});
