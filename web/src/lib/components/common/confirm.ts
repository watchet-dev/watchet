// Runs an action that needs a confirm token: asks the hub for one with the password (and the
// authenticator code, S18-CNF-1), then calls `run` with it. A wrong password comes back as the
// password field's error, a missing or wrong code as the code field's.
import { ApiError, confirm } from '#lib/api/http.js';
import { auth } from '#lib/stores/auth.svelte.js';
import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
import { isCodeError } from './twofactor.js';

export type ConfirmOutcome =
	| { ok: true }
	| {
			ok: false;
			password?: string;
			code?: string;
			message?: string;
			fields: Record<string, string>;
	  };

export async function withConfirm(
	password: string,
	action: string | undefined,
	target: string,
	run: (token: string | undefined) => Promise<void>,
	scope?: string,
	code = ''
): Promise<ConfirmOutcome> {
	try {
		const token = action ? await confirm(password, action, target, code) : undefined;
		await run(token);
		return { ok: true };
	} catch (e) {
		if (
			e instanceof ApiError &&
			(e.code === 'password_invalid' || e.code === 'invalid_credentials')
		)
			return { ok: false, password: errorMessage(e, scope), fields: {} };
		if (isCodeError(e)) {
			// TOTP was turned on in another tab of this session: /me again shows the code field.
			if (!auth.me?.user.totp) void auth.load();
			return { ok: false, code: errorMessage(e, scope), fields: {} };
		}
		const fields = fieldErrors(e, scope);
		return {
			ok: false,
			message: Object.keys(fields).length ? undefined : errorMessage(e, scope),
			fields
		};
	}
}
