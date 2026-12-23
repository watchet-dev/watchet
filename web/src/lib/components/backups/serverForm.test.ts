import { describe, expect, it } from 'vitest';
import {
	emptyServerForm,
	lowSpace,
	missingServerFields,
	portOf,
	serverAddress,
	serverCause,
	serverErrorKey,
	serverProposal,
	type ServerForm
} from './serverForm.js';

const filled: ServerForm = {
	name: ' NAS ',
	host: ' nas.example.com ',
	port: ' 2222 ',
	username: ' backup ',
	path: ' dumps ',
	auth: 'password',
	password: ' with spaces '
};

describe('serverProposal', () => {
	it('S19-UI-1 trims every field but the password, whose spaces may be part of it', () => {
		expect(serverProposal(filled, 'ssh-ed25519 AAAA')).toEqual({
			kind: 'sftp',
			name: 'NAS',
			host: 'nas.example.com',
			port: 2222,
			username: 'backup',
			path: 'dumps',
			auth: 'password',
			password: ' with spaces ',
			host_key: 'ssh-ed25519 AAAA'
		});
	});

	it('S19-UI-1 a sign-in with a key sends no password typed before', () => {
		expect(serverProposal({ ...filled, auth: 'key' }, 'k')).toMatchObject({
			auth: 'key',
			password: ''
		});
	});
});

describe('portOf', () => {
	it.each([
		['', 22],
		[' 23 ', 23],
		['65535', 65535],
		['0', null],
		['65536', null],
		['2e1', null],
		['ssh', null]
	])('S19-UI-1 reads %j as %j', (raw, port) => {
		expect(portOf(raw)).toBe(port);
	});
});

describe('missingServerFields', () => {
	it('S19-UI-1 names the empty required fields; the path and the port may be empty', () => {
		expect(missingServerFields(emptyServerForm())).toEqual(['name', 'host', 'username']);
		expect(missingServerFields({ ...filled, path: '', port: '' })).toEqual([]);
	});

	it('S19-UI-1 a password is required only for a sign-in with one', () => {
		expect(missingServerFields({ ...filled, password: '' })).toEqual(['password']);
		expect(missingServerFields({ ...filled, password: '', auth: 'key' })).toEqual([]);
	});
});

describe('serverCause', () => {
	it('S19-UI-1 tells a refused sign-in from a folder that may not be written', () => {
		expect(serverCause('login', 'denied')).toBe('login');
		expect(serverCause('folder', 'denied')).toBe('denied');
	});

	it('S19-UI-1 knows the codes of the hub and leaves those of S3 alone', () => {
		for (const code of ['unreachable', 'blocked', 'algorithms', 'host_key', 'no_sftp', 'full'])
			expect(serverCause('connect', code)).toBe(code);
		for (const code of ['failed', 'AccessDenied', 'request_failed'])
			expect(serverCause('put', code)).toBeNull();
	});
});

describe('the current server', () => {
	it('S19-UI-1 names a class it does not know as a failure', () => {
		expect(serverErrorKey('host_key')).toBe('backups.server.error.host_key');
		expect(serverErrorKey('new class')).toBe('backups.server.error.failed');
	});

	it('S19-UI-1 puts an IPv6 address in brackets', () => {
		expect(serverAddress({ host: 'nas.example.com', port: 22 })).toBe('nas.example.com:22');
		expect(serverAddress({ host: '2001:db8::1', port: 23 })).toBe('[2001:db8::1]:23');
	});

	it('S19-UI-1 is low on space below a tenth, never when the space is unknown', () => {
		expect(lowSpace({ free_bytes: 9, total_bytes: 100 })).toBe(true);
		expect(lowSpace({ free_bytes: 10, total_bytes: 100 })).toBe(false);
		expect(lowSpace({ free_bytes: null, total_bytes: null })).toBe(false);
	});
});
