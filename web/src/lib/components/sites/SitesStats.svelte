<script lang="ts">
	// Four stat tiles above the sites table (mockup L "Sites").
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import StatCard from './StatCard.svelte';
	import type { SitesSummary } from './chart.js';
	import { pct } from './format.js';

	type Props = { sum: SitesSummary; certs: number | null; warnDays: number };
	let { sum, certs, warnDays }: Props = $props();
</script>

<div class="grid grid-cols-4 gap-4">
	<StatCard label={t('sites.stat.up_now')}>
		{#snippet value()}
			<span class:text-success={sum.down === 0 && sum.up > 0}>{sum.up}</span><small
				class="ml-1 text-sm font-medium text-text-muted"
			>
				{t('sites.stat.of', { n: sum.active })}
			</small>
		{/snippet}
		{#snippet sub()}
			{#if sum.down}<span class="text-danger">{tn('sites.stat.down', sum.down)}</span>
			{:else if sum.degraded}<span class="text-warning">
					{tn('sites.stat.degraded', sum.degraded)}
				</span>
			{:else if sum.paused}{tn('sites.stat.paused', sum.paused)}
			{:else}{t('sites.stat.all_up')}{/if}
		{/snippet}
	</StatCard>
	<StatCard label={t('sites.stat.uptime')}>
		{#snippet value()}
			{pct(sum.uptime24)}{#if sum.uptime24 != null}<small
					class="ml-1 text-sm font-medium text-text-muted"
				>
					%
				</small>{/if}
		{/snippet}
		{#snippet sub()}{t('sites.stat.all_together')}{/snippet}
	</StatCard>
	<StatCard label={t('sites.stat.avg_response')}>
		{#snippet value()}
			{sum.avgMs == null
				? '—'
				: Math.round(sum.avgMs).toLocaleString('en')}{#if sum.avgMs != null}<small
					class="ml-1 text-sm font-medium text-text-muted"
				>
					ms
				</small>{/if}
		{/snippet}
		{#snippet sub()}{t('sites.stat.last_24h')}{/snippet}
	</StatCard>
	<StatCard label={t('sites.stat.certificates')}>
		{#snippet value()}
			<span class:text-warning={!!certs}>{certs ?? '—'}</span><small
				class="ml-1 text-sm font-medium text-text-muted"
			>
				{t('sites.stat.need_attention')}
			</small>
		{/snippet}
		{#snippet sub()}{t('sites.stat.within', { n: warnDays })}{/snippet}
	</StatCard>
</div>
