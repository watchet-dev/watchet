// Rule form logic (S1-API-4, S1-API-5): drafts, request bodies, ordering and error mapping.
import { ApiError } from '#lib/api/http.js';
import type { Rule } from '#lib/api/types/notifications.js';
import { t } from '#lib/i18n/index.svelte.js';
import { errorMessage, fieldMessage } from '#lib/utils/errors.js';
import { hasThreshold, hasWarnDays, thresholdMessage, validThreshold } from './kinds.js';

/** Repeat choices; the hub accepts 0 or 300–604800 s. */
export const repeatOptions = [0, 300, 900, 1800, 3600, 10_800, 21_600, 43_200, 86_400, 604_800];

export type RuleDraft = {
	name: string;
	threshold: string;
	/** Minutes in the form, seconds on the wire. */
	duration_min: string;
	repeat_s: number;
	channel_ids: string[];
	enabled: boolean;
};

export const draftOfRule = (r: Rule): RuleDraft => ({
	name: r.name,
	threshold: String(r.threshold),
	duration_min: String(Math.round((r.duration_s / 60) * 100) / 100),
	repeat_s: r.repeat_s,
	channel_ids: [...r.channel_ids],
	enabled: r.enabled
});

const fields = (d: RuleDraft) => ({
	name: d.name.trim(),
	threshold: Number(d.threshold),
	duration_s: Math.round(Number(d.duration_min) * 60),
	repeat_s: d.repeat_s,
	channel_ids: d.channel_ids,
	enabled: d.enabled
});

const sameSet = (a: string[], b: string[]) =>
	a.length === b.length && a.every((x) => b.includes(x));

/** Only the fields that changed. */
export function patchRuleBody(r: Rule, d: RuleDraft) {
	const f = fields(d);
	const body: Record<string, unknown> = {};
	if (f.name !== r.name) body.name = f.name;
	if (f.threshold !== r.threshold) body.threshold = f.threshold;
	if (f.duration_s !== r.duration_s) body.duration_s = f.duration_s;
	if (f.repeat_s !== r.repeat_s) body.repeat_s = f.repeat_s;
	if (f.enabled !== r.enabled) body.enabled = f.enabled;
	if (!sameSet(f.channel_ids, r.channel_ids)) body.channel_ids = f.channel_ids;
	return body;
}

/** A per-target override of `base` (a global rule of the same kind). */
export const createRuleBody = (base: Rule, targetId: string, d: RuleDraft) => ({
	...fields(d),
	kind: base.kind,
	target_type: base.target_type,
	target_id: targetId
});

/** Grouped by source type; the global rule of a kind first, then its overrides. */
export function sortRules(rules: Rule[]): Rule[] {
	return [...rules].sort(
		(a, b) =>
			a.target_type.localeCompare(b.target_type) ||
			a.kind.localeCompare(b.kind) ||
			Number(b.global) - Number(a.global) ||
			a.name.localeCompare(b.name)
	);
}

export type RuleErrors = Partial<
	Record<
		'name' | 'threshold' | 'duration_s' | 'repeat_s' | 'channel_ids' | 'target_id' | 'form',
		string
	>
>;

/**
 * Checks before sending. An empty number would go out as 0, and the hub never opens an alert whose
 * threshold is 0 or less, or over 100 percent.
 */
export function validateRule(kind: string, d: RuleDraft): RuleErrors {
	const e: RuleErrors = {};
	if (hasThreshold(kind)) {
		if (!d.threshold.trim()) e.threshold = fieldMessage('required');
		else if (!validThreshold(kind, Number(d.threshold))) e.threshold = thresholdMessage(kind);
	}
	const days = Number(d.threshold);
	if (hasWarnDays(kind) && days !== 0 && !(Number.isInteger(days) && days >= 1 && days <= 365))
		e.threshold = t('notifications.rule.warn_days_range');
	if (!d.duration_min.trim()) e.duration_s = fieldMessage('required');
	return e;
}

export function ruleErrors(e: unknown): RuleErrors {
	if (!(e instanceof ApiError)) return { form: errorMessage(e) };
	if (e.code === 'rule_exists') return { target_id: t('notifications.rule.exists') };
	if (e.code === 'rule_mandatory') return { form: t('notifications.rule.mandatory_text') };
	if (e.code !== 'validation') return { form: errorMessage(e) };
	const out: RuleErrors = {};
	const known = [
		'name',
		'threshold',
		'duration_s',
		'repeat_s',
		'channel_ids',
		'target_id'
	] as const;
	for (const [key, f] of Object.entries(e.fields)) {
		const k = known.find((x) => x === key);
		if (k) out[k] = f.message;
		else out.form = f.message;
	}
	if (!Object.keys(out).length) out.form = e.message;
	return out;
}
