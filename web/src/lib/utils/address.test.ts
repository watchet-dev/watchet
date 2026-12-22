import { describe, expect, it } from 'vitest';
import { hasQuerySecret, isPlainPublic } from './address.js';

describe('isPlainPublic', () => {
	it('S15-CH-4 warns about plain http to a public address only', () => {
		for (const url of [
			'http://ntfy.example.com',
			' http://hooks.example.com/x ',
			'http://8.8.8.8',
			'http://172.32.0.1',
			'http://[2606:4700::1111]/'
		])
			expect(isPlainPublic(url), url).toBe(true);
		for (const url of [
			'https://ntfy.example.com',
			'http://localhost:8080',
			'http://127.0.0.1',
			'http://10.0.0.5',
			'http://172.16.0.1',
			'http://192.168.1.10:2586',
			'http://100.64.0.1',
			'http://box.tailnet.ts.net',
			'http://ntfy',
			'http://nas.local',
			'http://[::1]',
			'http://[fd00::1]',
			'',
			'http://'
		])
			expect(isPlainPublic(url), url).toBe(false);
	});
});

describe('hasQuerySecret', () => {
	it('S2-API-22 finds a parameter that looks like a secret', () => {
		for (const query of [
			'api_key=1',
			'a=1&access-token=x',
			'Password=x',
			'sig=x',
			'client_secret=x',
			'key=x',
			'auth=x'
		])
			expect(hasQuerySecret(`https://example.com/health?${query}`), query).toBe(true);
		for (const url of [
			'https://example.com/health?page=1&keyword=x&author=x&monkey=1',
			'https://example.com/token',
			'https://example.com/health?token=',
			'example.com?token=x',
			''
		])
			expect(hasQuerySecret(url), url).toBe(false);
	});
});
