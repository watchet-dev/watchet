import { describe, expect, it } from 'vitest';
import type { ApiToken } from '#lib/api/types/account.js';
import { connectCommand, isExpired, tokenAreas, tryCommand } from './tokens.js';

const until = (expires_ms: number | null) => ({ expires_ms }) as ApiToken;

describe('S26-UI-1 API tokens', () => {
	it('expire at their end, and never without one', () => {
		expect([until(null), until(1000), until(1001)].map((t) => isExpired(t, 1000))).toEqual([
			false,
			true,
			false
		]);
	});

	it('name each area they change once', () => {
		expect(tokenAreas(['errors.triage', 'sites.manage', 'errors.projects'])).toEqual([
			'sites',
			'errors'
		]);
		expect(tokenAreas([])).toEqual([]);
	});

	it('come with a command that tries them', () => {
		expect(tryCommand('https://hub.example.com', 'shop', 'wtp_x')).toBe(
			'TOKEN=wtp_x\ncurl -H "Authorization: Bearer $TOKEN" \\\n  https://hub.example.com/api/watchet/w/shop/sites'
		);
	});

	it('come with a command that connects an assistant', () => {
		expect(connectCommand('https://hub.example.com', 'wtp_x')).toBe(
			'TOKEN=wtp_x\nclaude mcp add --transport http watchet https://hub.example.com/api/watchet/mcp \\\n  --header "Authorization: Bearer $TOKEN"'
		);
	});
});
