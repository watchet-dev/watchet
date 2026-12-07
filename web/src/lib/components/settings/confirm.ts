// Runs an action that needs a confirm token: asks the hub for one with the password, then calls
// `run` with it. A wrong password comes back as a field error of the password input.
import { ApiError, confirm } from '#lib/api/http.js';
import { errorText, fieldErrors } from './errors.js';

export type ConfirmOutcome =
	{ ok: true } | { ok: false; password?: string; message?: string; fields: Record<string, string> };

export async function withConfirm(
	password: string,
	action: string | undefined,
	target: string,
	run: (token: string | undefined) => Promise<void>
): Promise<ConfirmOutcome> {
	try {
		const token = action ? await confirm(password, action, target) : undefined;
		await run(token);
		return { ok: true };
	} catch (e) {
		if (e instanceof ApiError && e.code === 'password_invalid')
			return { ok: false, password: errorText(e), fields: {} };
		const fields = fieldErrors(e);
		return {
			ok: false,
			message: Object.keys(fields).length ? undefined : errorText(e),
			fields
		};
	}
}
