// The spike alert of one project is a rule of its own that wins over the workspace's rule (S24-SPK-1).
import type { Rule } from '#lib/api/types/notifications.js';

export const SPIKE = 'error_spike';

/** The project's own rule, the workspace's one, and whether spikes of the project alert. */
export function spikeRules(rules: Rule[], projectId: string) {
	const spikes = rules.filter((r) => r.kind === SPIKE);
	const own = spikes.find((r) => r.target_id === projectId);
	const global = spikes.find((r) => r.global);
	return { own, global, on: (own ?? global)?.enabled ?? false };
}

/** The hub takes rule names of up to 80 characters, and a project name may have as many. */
const NAME_MAX = 80;

/** A new rule of the project; it keeps the channels and the repeat of the workspace's rule. */
export const spikeRuleBody = (
	global: Rule | undefined,
	projectId: string,
	name: string,
	enabled: boolean
) => ({
	name: [...name].slice(0, NAME_MAX).join(''),
	kind: SPIKE,
	target_type: 'error_project',
	target_id: projectId,
	threshold: 0,
	duration_s: 0,
	repeat_s: global?.repeat_s ?? 0,
	channel_ids: global?.channel_ids ?? [],
	enabled
});
