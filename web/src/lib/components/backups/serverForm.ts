// A workspace's own storage on an SFTP server (stage 19, S19-UI-1): the form, the address, what a failed check or a
// failing server means, and the free space.
import type { ServerAuth, Target, TargetLogin, TargetProposal } from '#lib/api/types/backups.js';

export type LoginForm = { auth: ServerAuth; password: string };

export type ServerForm = LoginForm & {
	name: string;
	host: string;
	port: string;
	username: string;
	path: string;
};

export const emptyLoginForm = (): LoginForm => ({ auth: 'key', password: '' });

export const emptyServerForm = (): ServerForm => ({
	name: '',
	host: '',
	port: '22',
	username: '',
	path: '',
	...emptyLoginForm()
});

/** A TCP port from its input: 22 when empty, null when it is none. */
export function portOf(raw: string): number | null {
	const s = raw.trim();
	if (!s) return 22;
	const n = Number(s);
	return /^\d+$/.test(s) && n >= 1 && n <= 65535 ? n : null;
}

/** The sign-in as the API takes it. A password is sent as typed: a space may be part of it. */
export const loginOf = (f: LoginForm): Required<Pick<TargetLogin, 'auth' | 'password'>> => ({
	auth: f.auth,
	password: f.auth === 'password' ? f.password : ''
});

export const serverProposal = (f: ServerForm, hostKey: string): TargetProposal => ({
	kind: 'sftp',
	name: f.name.trim(),
	host: f.host.trim(),
	port: portOf(f.port) ?? 0,
	username: f.username.trim(),
	path: f.path.trim(),
	...loginOf(f),
	host_key: hostKey
});

export const missingLoginFields = (f: LoginForm): string[] =>
	f.auth === 'password' && !f.password ? ['password'] : [];

/** API names of the required fields still empty; the hub stays the judge of their content. */
export const missingServerFields = (f: ServerForm): string[] => [
	...(['name', 'host', 'username'] as const).filter((k) => !f[k].trim()),
	...missingLoginFields(f)
];

export type ServerCause =
	| 'unreachable'
	| 'blocked'
	| 'algorithms'
	| 'host_key'
	| 'login'
	| 'no_sftp'
	| 'denied'
	| 'missing'
	| 'full';

/** Why the check of an SFTP server failed, null for a code that tells nothing more than itself (S19-TGT-4). */
export function serverCause(step: string, code: string): ServerCause | null {
	switch (code) {
		case 'denied':
			return step === 'login' ? 'login' : 'denied';
		case 'unreachable':
		case 'blocked':
		case 'algorithms':
		case 'host_key':
		case 'no_sftp':
		case 'missing':
		case 'full':
			return code;
	}
	return null;
}

const ERRORS: readonly string[] = [
	'denied',
	'missing',
	'unreachable',
	'blocked',
	'host_key',
	'full'
];

/** The catalog key of what is wrong with the current server (S19-TGT-9). */
export const serverErrorKey = (code: string): string =>
	`backups.server.error.${ERRORS.includes(code) ? code : 'failed'}`;

/** "host:port", an IPv6 address in brackets. */
export const serverAddress = (t: Pick<Target, 'host' | 'port'>): string =>
	`${t.host.includes(':') ? `[${t.host}]` : t.host}:${t.port}`;

/** Less than a tenth of the server's disk is free (S19-SPC-2). */
export const lowSpace = (t: Pick<Target, 'free_bytes' | 'total_bytes'>): boolean =>
	t.free_bytes != null && t.total_bytes != null && t.free_bytes < t.total_bytes / 10;
