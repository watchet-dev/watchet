// Helpers of the Errors area that the shared kit does not cover: the event clock, level tones.
import { ApiError } from '#lib/api/http.js';
import { i18n, t } from '#lib/i18n/index.svelte.js';
import type { Tone } from '#lib/components/common/styles.js';
import { timeAgo, userTz as tz } from '#lib/utils/time.js';

/** "41 min. ago"; the table form of timeAgo. */
export const ago = (ms: number, now = Date.now()) => timeAgo(ms, now, 'short');

export const clock = (ms: number, seconds = false) =>
	new Intl.DateTimeFormat(i18n.lang, {
		hour: '2-digit',
		minute: '2-digit',
		second: seconds ? '2-digit' : undefined,
		hourCycle: 'h23',
		timeZone: tz()
	}).format(ms);

/** First field error of a failed write, for a field-level message. */
export const fieldErr = (e: unknown, field: string) =>
	e instanceof ApiError && e.fields[field] ? t('errors.error.field_invalid') : '';

export const levelTone = (l: string): Tone =>
	l === 'fatal' || l === 'error'
		? 'danger'
		: l === 'warning'
			? 'warning'
			: l === 'info'
				? 'info'
				: 'neutral';
