// The text of a failed target probe: the step (translated) and the S3 code (S14-UI-1).
import { ApiError } from '#lib/api/http.js';
import { t } from '#lib/i18n/index.svelte.js';
import { probeFailure } from './targets.js';

/** The probe failure as a sentence, else null. */
export function probeMessage(e: unknown): string | null {
	const p = probeFailure(e);
	return p
		? t('backups.target.probe_failed', { step: t(`backups.target.step.${p.step}`), code: p.code })
		: null;
}

/** Turns a probe failure into an error whose message reads well in a dialog; others pass. */
export function explainProbe(e: unknown): unknown {
	const m = probeMessage(e);
	return m && e instanceof ApiError ? new ApiError(e.status, e.code, m, e.fields, e.requestId) : e;
}
