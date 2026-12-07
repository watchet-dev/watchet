// Runs an action that needs a confirm token: asks the hub for one with the password, then calls
// `run` with it. A wrong password comes back as the password field's error.
import { ApiError, confirm } from '#lib/api/http.js';
import { errorMessage, fieldErrors } from '#lib/utils/errors.js';

export type ConfirmOutcome =
	{ ok: true } | { ok: false; password?: string; message?: string; fields: Record<string, string> };

export async function withConfirm(
	password: string,
	action: string | undefined,
	target: string,
	run: (token: string | undefined) => Promise<void>,
	scope?: string
): Promise<ConfirmOutcome> {
	try {
		const token = action ? await confirm(password, action, target) : undefined;
		await run(token);
		return { ok: true };
	} catch (e) {
		if (
			e instanceof ApiError &&
			(e.code === 'password_invalid' || e.code === 'invalid_credentials')
		)
			return { ok: false, password: errorMessage(e, scope), fields: {} };
		const fields = fieldErrors(e, scope);
		return {
			ok: false,
			message: Object.keys(fields).length ? undefined : errorMessage(e, scope),
			fields
		};
	}
}
