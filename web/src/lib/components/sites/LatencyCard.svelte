<script lang="ts">
	// Response time panel with the range control (1 h / 24 h / 7 d / 30 d / 90 d), polled every 30 s.
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Latency, LatencyRange } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import ErrorCallout from './ErrorCallout.svelte';
	import LatencyChart from './LatencyChart.svelte';
	import Skeleton from './Skeleton.svelte';
	import { latency } from './format.js';
	import { card } from './ui.js';

	type Props = { slug: string; id: string; current: number | null };
	let { slug, id, current }: Props = $props();
	const RANGES: LatencyRange[] = ['1h', '24h', '7d', '30d', '90d'];
	let range = $state<LatencyRange>('24h');

	const res = poll(
		(signal) => api.get<Latency>(ws(slug, `/sites/${id}/latency`), { query: { range }, signal }),
		30_000
	);
	$effect(() => res.start());
	const data = $derived(res.data?.range === range ? res.data : undefined);
</script>

<section class="{card} p-5">
	<div class="mb-4 flex items-center gap-3">
		<h2 class="text-[15px] font-semibold">{t('sites.chart.title')}</h2>
		<span class="ml-auto text-lg font-semibold tabular-nums">{latency(current)}</span>
		<div
			class="inline-flex h-8 items-center rounded-lg border border-border-default p-0.5"
			role="group"
		>
			{#each RANGES as r (r)}
				<button
					type="button"
					aria-pressed={range === r}
					class={cn(
						'h-full cursor-pointer rounded-md px-2.5 text-xs font-semibold text-text-tertiary hover:text-text-primary',
						range === r && 'bg-surface-selected text-text-primary'
					)}
					onclick={() => (range = r)}
				>
					{t(`sites.range.${r}`)}
				</button>
			{/each}
		</div>
	</div>
	{#if res.error && !data}
		<ErrorCallout error={res.error} onretry={res.refresh} />
	{:else if !data}
		<Skeleton class="h-60" />
	{:else}
		<LatencyChart {data} />
	{/if}
</section>
