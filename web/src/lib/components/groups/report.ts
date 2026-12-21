// The words of a finished bulk action (S17-UI-3): how many items changed and why the others did not.
import { has, t, tn } from '#lib/i18n/index.svelte.js';
import { toast } from '#lib/components/common/toast.js';
import type { Summary } from './bulk.js';

/** Failed items named in a report; the rest are only counted, so a refused run of 100 stays short. */
const MAX_LINES = 10;

export function failureText(code: string, message: string): string {
	if (has(`groups.fail.${code}`)) return t(`groups.fail.${code}`);
	return message ? t('groups.fail.other', { message }) : t('groups.fail.unknown');
}

/** A line per failed item, at most MAX_LINES, then "and N more". */
export function failureLines(failed: Summary['failed'], nameOf: (id: string) => string): string[] {
	const lines = failed
		.slice(0, MAX_LINES)
		.map((f) =>
			t('groups.result.line', { name: nameOf(f.id), reason: failureText(f.code, f.message) })
		);
	if (failed.length > MAX_LINES)
		lines.push(t('groups.result.more', { n: failed.length - MAX_LINES }));
	return lines;
}

/** One toast: "N updated" alone when all went through, else with the failed items. */
export function reportBulk(sum: Summary, nameOf: (id: string) => string) {
	const updated = tn('groups.result.updated', sum.ok);
	if (sum.failed.length === 0) return toast.success(updated);
	const lines = failureLines(sum.failed, nameOf);
	toast.error(`${updated}, ${tn('groups.result.failed', sum.failed.length)}`, lines.join('; '));
}
