<script lang="ts">
	// The hub's health (GET /health): the database write probe and each component (disk, network,
	// site checks, DB integrity, …) with the failure detail. The hub_health incident opens when one
	// of them fails, and links to the page this card sits on.
	import { poll } from '#lib/api/poll.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { healthRows, readHealth } from './health.js';

	const KNOWN = new Set([
		'database',
		'disk',
		'network',
		'checks',
		'maintenance',
		'db_integrity',
		'metrics_rollup'
	]);
	const label = (name: string) => (KNOWN.has(name) ? t(`admin.sys.health.${name}`) : name);

	const res = poll((signal) => readHealth(signal), 30_000);
	$effect(() => res.start());
	const rows = $derived(res.data ? healthRows(res.data) : []);
</script>

<Card.Root>
	<Card.Header class="pb-2">
		<Card.Title>{t('admin.sys.health')}</Card.Title>
		{#if res.data}
			<Card.Action>
				<StatusBadge tone={res.data.ok ? 'success' : 'danger'}>
					{res.data.ok ? t('admin.sys.ok') : t('admin.sys.health_failing')}
				</StatusBadge>
			</Card.Action>
		{/if}
	</Card.Header>
	{#if res.error && !res.data}
		<Card.Content>
			<ErrorState error={res.error} scope="settings" onretry={res.refresh} />
		</Card.Content>
	{:else}
		<dl class="px-5 pb-3">
			{#each rows as r (r.name)}
				<div class="flex items-baseline gap-4 border-b border-border-subtle py-2 last:border-b-0">
					<dt class="flex w-36 shrink-0 items-center gap-2 text-[0.8125rem] text-text-tertiary">
						<StatusDot tone={r.ok ? 'success' : 'danger'} />{label(r.name)}
					</dt>
					<dd class="min-w-0 flex-1 text-[0.8125rem] break-words">
						{r.ok ? t('admin.sys.ok') : r.detail || t('admin.sys.health_failed')}
					</dd>
				</div>
			{/each}
		</dl>
	{/if}
</Card.Root>
