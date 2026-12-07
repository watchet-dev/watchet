<script lang="ts">
	import type { AlertRule, Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ThresholdRow from './ThresholdRow.svelte';
	import { effectiveRules, SERVER_KINDS } from './metrics.js';
	import { card } from './ui.js';

	type Props = { slug: string; server: Server; rules: AlertRule[]; onchange: () => void };
	let { slug, server, rules, onchange }: Props = $props();
	const eff = $derived(effectiveRules(rules, server.id));
	const kinds = $derived(
		SERVER_KINDS.filter((k) => k !== 'container_down' || server.docker_enabled)
	);
</script>

<div class={card}>
	<div class="border-b border-border-subtle px-5 py-4">
		<h3 class="text-[15px] font-semibold">{t('servers.thr.title')}</h3>
		<p class="mt-0.5 text-[13px] text-text-secondary">
			{t('servers.thr.text', { s: server.offline_after_s })}
		</p>
	</div>
	<div class="divide-y divide-border-subtle">
		{#each kinds as kind (kind)}
			<ThresholdRow {kind} eff={eff[kind]} {slug} id={server.id} {onchange} />
		{/each}
	</div>
</div>
