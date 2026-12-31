import { describe, expect, it } from 'vitest';
import { rebaseDraft, snippet, SNIPPET_TABS } from './logic.js';

describe('rebaseDraft', () => {
	const base = { name: 'Shop', muted: null as number | null, origins: '', max: 1000 };

	it('takes the new values when nothing was typed', () => {
		const next = { name: 'Shop 2', muted: 5, origins: 'https://example.com', max: 10 };
		expect(rebaseDraft(base, { ...base }, next)).toEqual(next);
	});

	it('keeps typed fields over a mute and over a save of the same field', () => {
		const draft = { ...base, name: 'Mine', origins: 'https://example.com' };
		const next = { ...base, name: 'Theirs', muted: 5, max: 10 };
		expect(rebaseDraft(base, draft, next)).toEqual({
			name: 'Mine',
			muted: 5,
			origins: 'https://example.com',
			max: 10
		});
	});

	it('keeps a line break just typed', () => {
		const saved = { ...base, origins: 'https://a.example.com' };
		const draft = { ...saved, origins: 'https://a.example.com\n' };
		expect(rebaseDraft(saved, draft, { ...saved, muted: 5 })).toEqual({ ...draft, muted: 5 });
	});

	it('takes the saved form of what was sent and keeps what was typed since', () => {
		const sent = { ...base, name: 'Mine', origins: 'HTTPS://EXAMPLE.COM' };
		const draft = { ...sent, max: 50 };
		const saved = { ...base, name: 'Mine', origins: 'https://example.com' };
		expect(rebaseDraft(sent, draft, saved)).toEqual({ ...saved, max: 50 });
	});
});

describe('snippet', () => {
	it('shows for every SDK how to set the release, outside the code to copy', () => {
		for (const tab of SNIPPET_TABS) {
			const code = snippet(tab, 'https://k@hub.example.com/1');
			expect(code.release).toMatch(/release/i);
			expect(code.config).not.toMatch(/release/i);
		}
	});

	it('turns gzip on for Python, whose SDK may send Brotli', () => {
		expect(snippet('python', 'https://k@hub.example.com/1').config).toBe(
			`import sentry_sdk

sentry_sdk.init(
    dsn="https://k@hub.example.com/1",
    _experiments={"transport_compression_algo": "gzip"},
)`
		);
	});
});
