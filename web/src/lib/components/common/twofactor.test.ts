import { describe, expect, it } from 'vitest';
import { ApiError } from '#lib/api/http.js';
import { isAppCode, isCodeError, needsCode, recoveryFile } from './twofactor.js';

describe('needsCode', () => {
	it('S18-CNF-1 asks for a code on the listed actions when TOTP is on', () => {
		for (const action of [
			'user.admin',
			'user.status',
			'workspace.delete',
			'workspace.owner',
			'workspace.limits',
			'workspace_invite.create',
			'ownership_invite.create',
			'owner.transfer',
			'backup.read_access',
			'backup.allow_large_cleanup',
			'user.totp_reset',
			'member.remove',
			'member.update',
			'member.self',
			'invite.create',
			'settings.netcheck',
			'settings.urls',
			'settings.retention',
			'workspace.totp_off',
			'smtp.update',
			'smtp.delete',
			'telegram_bot.update',
			'telegram_bot.delete'
		])
			expect(needsCode(action, true), action).toBe(true);
	});

	it('S14-TGT-2 S14-TGT-3 asks for a code to propose and to approve a storage change', () => {
		expect(needsCode('backup.target_propose', true)).toBe(true);
		expect(needsCode('backup.target_approve', true)).toBe(true);
	});

	it('S14-TGT-11 asks for a code to replace the key of the bucket', () => {
		expect(needsCode('backup.target_key', true)).toBe(true);
	});

	it('S18-CNF-1 leaves other actions and users without TOTP as they were', () => {
		expect(needsCode('workspace.suspend', true)).toBe(false);
		expect(needsCode(undefined, true)).toBe(false);
		expect(needsCode('user.admin', false)).toBe(false);
	});
});

describe('isCodeError', () => {
	it('S18-CNF-1 tells code errors from password errors', () => {
		expect(isCodeError(new ApiError(403, 'totp_code_invalid', ''))).toBe(true);
		expect(isCodeError(new ApiError(403, 'totp_code_required', ''))).toBe(true);
		expect(isCodeError(new ApiError(403, 'password_invalid', ''))).toBe(false);
		expect(isCodeError(new Error('x'))).toBe(false);
	});
});

describe('isAppCode', () => {
	it.each([
		['123456', true],
		[' 123 456 ', true],
		['12345', false],
		['1234567', false],
		['aaaaa-bbbbb', false],
		['', false]
	])('S18-LOG-5 tells an authenticator code from a recovery code: %j', (code, want) => {
		expect(isAppCode(code)).toBe(want);
	});
});

describe('recoveryFile', () => {
	it('S18-ENR-2 puts one code per line under a header naming the hub and the account', () => {
		expect(
			recoveryFile(
				'Коды восстановления Watchet',
				['aaaaa-bbbbb', 'ccccc-ddddd'],
				'https://hub.example.com',
				'a@example.com'
			)
		).toBe(`Коды восстановления Watchet
https://hub.example.com
a@example.com

aaaaa-bbbbb
ccccc-ddddd
`);
	});
});
