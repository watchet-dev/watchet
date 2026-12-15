import { describe, expect, it } from 'vitest';
import { checkDetail } from './check.js';

describe('checkDetail', () => {
	it('shows the status code and the latency of a check', () => {
		expect(
			checkDetail({ ts_ms: 0, ok: true, status_code: 200, latency_ms: 182, error: null })
		).toBe('HTTP 200 · 182 ms');
	});

	it('shows the error of a check without a response', () => {
		expect(
			checkDetail({
				ts_ms: 0,
				ok: false,
				status_code: null,
				latency_ms: null,
				error: 'dial tcp: connection refused'
			})
		).toBe('dial tcp: connection refused');
	});
});
