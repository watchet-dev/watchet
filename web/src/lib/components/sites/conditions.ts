// The conditions an HTTP check puts on the response (S23-VAL-1): form rows, checks before sending and how a condition
// or a failed one reads.
import type { Condition, ConditionOp, ConditionSource } from '#lib/api/types/sites.js';
import { t } from '#lib/i18n/index.svelte.js';

export const SOURCES: ConditionSource[] = ['json', 'header', 'body'];
export const OPS: Record<ConditionSource, ConditionOp[]> = {
	json: ['equals', 'not_equals', 'contains', 'exists', 'not_exists', 'greater', 'less'],
	header: ['equals', 'contains', 'exists', 'not_exists'],
	body: ['contains', 'not_contains']
};
export const MAX_CONDITIONS = 10;

export type ConditionRow = Condition & { id: number };

let rowId = 0;
export const conditionRow = (c: Partial<Condition> = {}): ConditionRow => ({
	source: 'json',
	name: '',
	op: 'equals',
	value: '',
	...c,
	id: ++rowId
});

export const needsValue = (op: ConditionOp) => op !== 'exists' && op !== 'not_exists';
const isNumeric = (op: ConditionOp) => op === 'greater' || op === 'less';

/** The row for another part of the response; a comparison that part does not have gives way to its first one. */
export const withSource = (row: ConditionRow, source: ConditionSource): ConditionRow => ({
	...row,
	source,
	op: OPS[source].includes(row.op) ? row.op : OPS[source][0]
});

/** What the hub gets: no name for the body, no value for "exists". */
export const conditionDrafts = (rows: ConditionRow[]): Condition[] =>
	rows.map(({ source, name, op, value }) => ({
		source,
		name: source === 'body' ? '' : name.trim(),
		op,
		value: needsValue(op) ? value : ''
	}));

/** Error codes by API field name, at most one for a row; the hub checks paths and names. */
export function validateConditions(rows: ConditionRow[], head: boolean): Record<string, string> {
	const e: Record<string, string> = {};
	conditionDrafts(rows).forEach((c, i) => {
		const empty = c.source === 'json' && (c.op === 'equals' || c.op === 'not_equals');
		if (head && c.source !== 'header') e[`conditions.${i}.source`] = 'head';
		else if (c.source !== 'body' && !c.name) e[`conditions.${i}.name`] = 'condition_name';
		else if (needsValue(c.op) && !c.value && !empty) e[`conditions.${i}.value`] = 'required';
		else if (isNumeric(c.op) && !NUMBER.test(c.value.trim())) e[`conditions.${i}.value`] = 'number';
	});
	return e;
}

/** The error of one row, whichever of its fields it is about. */
export const rowError = (errors: Record<string, string>, i: number): string | undefined =>
	['source', 'name', 'op', 'value'].map((f) => errors[`conditions.${i}.${f}`]).find(Boolean);

const subject = (source: string, name: string) =>
	[t(`sites.condition.source.${source}`), name].filter(Boolean).join(' ');

/** The errors after row i is removed: its own go, those of the rows below follow their rows. */
export const withoutRow = (errors: Record<string, string>, i: number): Record<string, string> =>
	Object.fromEntries(
		Object.entries(errors).flatMap(([key, text]) => {
			const m = /^conditions\.(\d+)(\..+)$/.exec(key);
			const at = m ? Number(m[1]) : -1;
			if (!m || at < i) return [[key, text]];
			return at === i ? [] : [[`conditions.${at - 1}${m[2]}`, text]];
		})
	);

/** A condition in words, for the settings card. */
export const conditionText = (c: Condition): string =>
	t(needsValue(c.op) ? 'sites.condition.text' : 'sites.condition.text_bare', {
		what: subject(c.source, c.name),
		op: t(`sites.condition.op.${c.op}`),
		value: c.value
	});

/** The hub's reason of a failed check; the ones about conditions read in the user's language (S23-ERR-1). */
export function reasonText(reason: string): string {
	if (reason === 'http: response is not JSON') return t('sites.condition.not_json');
	if (reason === 'http: response over 1 MiB') return t('sites.condition.too_large');
	const m = FAILED.exec(reason);
	if (!m) return reason;
	return t('sites.condition.failed', {
		n: m[1],
		what: t(`sites.condition.reason.${m[4]}`, {
			what: t(`sites.condition.what.${m[2] ?? 'body'}`, { name: m[3] ?? '' })
		})
	});
}

/** A decimal number as JSON writes it. */
const NUMBER = /^-?\d+(\.\d+)?(e[+-]?\d+)?$/i;
const FAILED = /^condition (\d+) not met: (?:(json|header) (.+)|body) (\w+)$/;
