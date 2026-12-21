import { describe, expect, it } from 'vitest';
import { ApiError } from '#lib/api/http.js';
import type { SMTPSettings } from '#lib/api/types/admin.js';
import { portFor, smtpBody, smtpDraft, smtpErrors } from './smtp.js';

const stored: SMTPSettings = {
	host: 'smtp.example.com',
	port: 587,
	security: 'starttls',
	user: 'watchet',
	password: '••••',
	from: 'alerts@example.com',
	daily_limit: 300,
	sent_24h: 12
};

describe('SMTP settings form (S15-SMTP-1, S15-UI-3)', () => {
	it('keeps the stored password unless a new one is typed', () => {
		const d = smtpDraft(stored);
		expect(d.password).toBe('');
		expect(smtpBody(d)).toEqual({
			host: 'smtp.example.com',
			port: 587,
			security: 'starttls',
			user: 'watchet',
			from: 'alerts@example.com',
			daily_limit: 300
		});
		expect(smtpBody({ ...d, password: ' s3cret ', host: ' mail.example.com ' })).toMatchObject({
			host: 'mail.example.com',
			password: ' s3cret '
		});
	});

	it('sends empty numbers as values the hub refuses', () => {
		const body = smtpBody({ ...smtpDraft(stored), port: null, daily_limit: null });
		expect(body.port).toBe(0);
		expect(body.daily_limit).toBe(-1);
	});

	it.each([
		['tls', 587, 465],
		['starttls', 465, 587],
		['tls', null, 465],
		['tls', 2525, 2525],
		['starttls', 25, 25]
	] as const)('portFor(%s, %s) → %s', (security, port, want) => {
		expect(portFor(security, port)).toBe(want);
	});

	it('maps field errors to their own texts', () => {
		const err = new ApiError(400, 'validation', 'invalid fields', {
			host: { code: 'invalid', message: 'expected a host name or an IP address' },
			password: { code: 'required', message: 'enter the password of this user' },
			port: { code: 'out_of_range', message: 'expected 1 to 65535' },
			extra: { code: 'invalid', message: 'x' }
		});
		expect(smtpErrors(err)).toEqual({
			host: 'Enter a host name or an IP address.',
			password: 'Enter the password of this user.',
			port: 'Outside the allowed range',
			form: 'Invalid value'
		});
	});

	it('asks for the password again when the server changes', () => {
		const err = new ApiError(400, 'validation', 'invalid fields', {
			password: { code: 'reenter', message: 'enter the password again for the new server' }
		});
		expect(smtpErrors(err)).toEqual({ password: 'The server changed: enter the password again.' });
	});

	it('explains a test without saved settings', () => {
		const err = new ApiError(409, 'smtp_off', 'the hub has no SMTP settings');
		expect(smtpErrors(err)).toEqual({ form: 'Save the SMTP settings first.' });
	});
});
