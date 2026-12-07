<script lang="ts">
	// Response time panel with the range control (1 h / 24 h / 7 d / 30 d / 90 d), polled every 30 s.
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Latency, LatencyRange } from '#lib/api/types/sites.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import LatencyChart from './LatencyChart.svelte';
	import { latency } from './format.js';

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

<Card.Root>
	<Card.Header class="flex items-center gap-3">
		<Card.Title>{t('sites.chart.title')}</Card.Title>
		<span class="ml-auto text-lg font-semibold tabular-nums">{latency(current)}</span>
		<ToggleGroup.Root
			type="single"
			variant="outline"
			size="sm"
			bind:value={
				() => range,
				(v) => {
					if (v) range = v;
				}
			}
		>
			{#each RANGES as r (r)}
				<ToggleGroup.Item value={r}>{t(`sites.range.${r}`)}</ToggleGroup.Item>
			{/each}
		</ToggleGroup.Root>
	</Card.Header>
	<Card.Content>
		{#if res.error && !data}
			<ErrorState error={res.error} onretry={res.refresh} />
		{:else if !data}
			<Skeleton class="h-60" />
		{:else}
			<LatencyChart {data} />
		{/if}
	</Card.Content>
</Card.Root>
