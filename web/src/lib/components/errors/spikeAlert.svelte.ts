// The spike switch of the settings form (S24-UI-2): it shows the rule in force and saves the project's own one.
import { all, api, ws } from '#lib/api/http.js';
import type { Rule } from '#lib/api/types/notifications.js';
import { kindLabel } from '#lib/components/notifications/kinds.js';
import { SPIKE, spikeRuleBody, spikeRules } from './spikeRule.js';

export class SpikeAlert {
	#rules = $state.raw<ReturnType<typeof spikeRules> | null>(null);
	#picked = $state<boolean | null>(null);
	error = $state.raw<unknown>(null);

	constructor(
		private slug: string,
		private projectId: string
	) {}

	get ready() {
		return this.#rules !== null;
	}
	get on() {
		return this.#picked ?? this.#rules?.on ?? false;
	}
	set on(v: boolean) {
		this.#picked = v === this.#rules?.on ? null : v;
	}
	get dirty() {
		return this.#picked !== null;
	}

	async load(signal?: AbortSignal) {
		try {
			const rules = await all<Rule>(ws(this.slug, '/alert-rules'), {}, signal);
			this.#rules = spikeRules(rules, this.projectId);
			this.error = null;
		} catch (e) {
			if (!signal?.aborted) this.error = e;
		}
	}

	async save(projectName: string) {
		const rules = this.#rules;
		const enabled = this.#picked;
		if (!rules || enabled === null) return;
		const path = ws(this.slug, '/alert-rules');
		const name = `${kindLabel(SPIKE)} · ${projectName}`;
		try {
			const own = rules.own
				? await api.patch<Rule>(`${path}/${rules.own.id}`, { enabled })
				: await api.post<Rule>(path, spikeRuleBody(rules.global, this.projectId, name, enabled));
			this.#rules = { ...rules, own, on: own.enabled };
			if (this.#picked === own.enabled) this.#picked = null;
		} catch (e) {
			// The rule may have been added or deleted elsewhere: the next save goes by what is there now.
			await this.load();
			throw e;
		}
	}
}
