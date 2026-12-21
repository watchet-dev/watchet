// Two-factor sign-in helpers (docs/spec/impl/stage-18/00-totp.md).
import { ApiError } from '#lib/api/http.js';

/** Confirm actions that also take an authenticator code from a user with TOTP on (S18-CNF-1, S14-TGT-2, S14-TGT-3, S14-TGT-11). */
const CODE_ACTIONS = new Set([
	'user.admin',
	'user.status',
	'workspace.delete',
	'workspace.owner',
	'ownership_invite.create',
	'owner.transfer',
	'backup.read_access',
	'backup.allow_large_cleanup',
	'backup.target_propose',
	'backup.target_approve',
	'backup.target_key',
	'user.totp_reset',
	'member.remove',
	'member.update',
	'member.self',
	'invite.create',
	'settings.netcheck',
	'smtp.update',
	'smtp.delete',
	'telegram_bot.update',
	'telegram_bot.delete'
]);

export function needsCode(action: string | undefined, totp: boolean): boolean {
	return totp && action !== undefined && CODE_ACTIONS.has(action);
}

/** A missing or wrong code: shown on the code field, not the password field. */
export function isCodeError(e: unknown): boolean {
	return (
		e instanceof ApiError && (e.code === 'totp_code_invalid' || e.code === 'totp_code_required')
	);
}

/** The text of the downloaded recovery codes file, under a title in the UI language. */
export function recoveryFile(title: string, codes: string[], hub: string, email: string): string {
	return [title, hub, email, '', ...codes, ''].join('\n');
}
