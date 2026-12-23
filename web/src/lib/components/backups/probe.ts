// The text of a failed target probe (S14-UI-1): what went wrong and what to fix when the S3 code names a known
// cause, else the step (translated) and the code. The check of an SFTP server has codes of the hub's own (S19-UI-1).
import { ApiError } from '#lib/api/http.js';
import { isCodeError } from '#lib/components/common/twofactor.js';
import { t } from '#lib/i18n/index.svelte.js';
import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
import { serverCause } from './serverForm.js';
import { probeCause, probeFailure } from './targets.js';

/** The probe failure as a sentence, else null. */
export function probeMessage(e: unknown): string | null {
	const p = probeFailure(e);
	if (!p) return null;
	const server = serverCause(p.step, p.code);
	if (server) return t(`backups.server.cause.${server}`);
	const cause = probeCause(p.code);
	return t(cause ? `backups.target.cause.${cause}` : 'backups.target.probe_failed', {
		step: t(`backups.target.step.${p.step}`),
		action: t(`backups.target.action.${p.step}`),
		code: p.code
	});
}

/** Turns a probe failure into an error whose message reads well in a dialog; others pass. */
export function explainProbe(e: unknown): unknown {
	const m = probeMessage(e);
	return m && e instanceof ApiError ? new ApiError(e.status, e.code, m, e.fields, e.requestId) : e;
}

export type DialogErrors = {
	password?: string;
	code?: string;
	fields: Record<string, string>;
	message: string;
};

/** Where a storage dialog shows a refused change: at the password, the code, the fields, or above the buttons. */
export function dialogErrors(e: unknown): DialogErrors {
	if (e instanceof ApiError && ['password_invalid', 'invalid_credentials'].includes(e.code))
		return { password: errorMessage(e, 'backups'), fields: {}, message: '' };
	if (isCodeError(e)) return { code: errorMessage(e, 'backups'), fields: {}, message: '' };
	const probe = probeMessage(e);
	const fields = probe ? {} : fieldErrors(e, 'backups');
	return {
		fields,
		message: probe ?? (Object.keys(fields).length ? '' : errorMessage(e, 'backups'))
	};
}
