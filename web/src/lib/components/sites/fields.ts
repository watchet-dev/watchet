// The texts of the fields the hub refused in the site form.
import type { ApiError } from '#lib/api/http.js';
import type { SiteType } from '#lib/api/types/sites.js';
import { t } from '#lib/i18n/index.svelte.js';
import { fieldErrors } from '#lib/utils/errors.js';

/** A refused target says why, not only "not allowed" (S11-VAL-4, S22-VAL-6), refused records say what to check. */
export function siteFieldErrors(e: ApiError, type: SiteType): Record<string, string> {
	const errors = fieldErrors(e, 'sites');
	const code = (field: string) => e.fields[field]?.code;
	for (const k of ['url', 'host', 'dns_server'])
		if (code(k) === 'not_allowed') errors[k] = t('sites.field.target_not_allowed');
	for (const [k, f] of Object.entries(e.fields)) {
		const part = CONDITION.exec(k)?.[1];
		if (part === 'source' && f.code === 'not_allowed') errors[k] = t('sites.form.err.head');
		if (part === 'name' && f.code === 'invalid') errors[k] = t('sites.form.err.condition_name');
		if (part === 'value' && f.code === 'invalid') errors[k] = t('sites.form.err.number');
	}
	if (type !== 'dns') return errors;
	if (code('host') === 'not_allowed') errors.host = t('sites.field.internal_name');
	if (code('host') === 'invalid') errors.host = t('sites.form.err.dns_host');
	if (code('dns_records') === 'invalid') errors.dns_records = t('sites.field.dns_records');
	if (code('dns_server') === 'invalid') errors.dns_server = t('sites.field.dns_server');
	return errors;
}

/** A field of one condition: `conditions.<n>.<field>` (S23-VAL-1). */
const CONDITION = /^conditions\.\d+\.(\w+)$/;
