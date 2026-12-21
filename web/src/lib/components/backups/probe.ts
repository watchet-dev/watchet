// The text of a failed target probe (S14-UI-1): what went wrong and what to fix when the S3 code names a known
// cause, else the step (translated) and the code.
import { ApiError } from '#lib/api/http.js';
import { t } from '#lib/i18n/index.svelte.js';
import { probeCause, probeFailure } from './targets.js';

/** The probe failure as a sentence, else null. */
export function probeMessage(e: unknown): string | null {
	const p = probeFailure(e);
	if (!p) return null;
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
