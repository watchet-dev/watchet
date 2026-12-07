<script lang="ts">
	import type { AlertRule, Server } from '#lib/api/types/servers.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ThresholdRow from './ThresholdRow.svelte';
	import { effectiveRules, SERVER_KINDS } from './metrics.js';

	type Props = { slug: string; server: Server; rules: AlertRule[]; onchange: () => void };
	let { slug, server, rules, onchange }: Props = $props();
	const eff = $derived(effectiveRules(rules, server.id));
	const kinds = $derived(
		SERVER_KINDS.filter((k) => k !== 'container_down' || server.docker_enabled)
	);
</script>

<Card.Root class="gap-0 pb-0">
	<Card.Header class="border-b border-border-subtle">
		<Card.Title>{t('servers.thr.title')}</Card.Title>
		<Card.Description>{t('servers.thr.text', { s: server.offline_after_s })}</Card.Description>
	</Card.Header>
	<div class="divide-y divide-border-subtle">
		{#each kinds as kind (kind)}
			<ThresholdRow {kind} eff={eff[kind]} {slug} id={server.id} {onchange} />
		{/each}
	</div>
</Card.Root>
