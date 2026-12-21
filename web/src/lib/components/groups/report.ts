// The words of a finished bulk action (S17-UI-3): how many items changed and why the others did not.
import { has, t, tn } from '#lib/i18n/index.svelte.js';
import { toast } from '#lib/components/common/toast.js';
import type { Summary } from './bulk.js';

export function failureText(code: string, message: string): string {
	if (has(`groups.fail.${code}`)) return t(`groups.fail.${code}`);
	return message ? t('groups.fail.other', { message }) : t('groups.fail.unknown');
}

/** One toast: "N updated" alone when all went through, else with a line per failed item. */
export function reportBulk(sum: Summary, nameOf: (id: string) => string) {
	const updated = tn('groups.result.updated', sum.ok);
	if (sum.failed.length === 0) return toast.success(updated);
	const lines = sum.failed.map((f) =>
		t('groups.result.line', { name: nameOf(f.id), reason: failureText(f.code, f.message) })
	);
	toast.error(`${updated}, ${tn('groups.result.failed', sum.failed.length)}`, lines.join('; '));
}
