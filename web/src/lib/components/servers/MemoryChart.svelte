<script lang="ts">
	// Memory chart: used (with the max band on the 1m and 1h tiers), cached and swap.
	import type { LatestSample, Series } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ChartPanel from './ChartPanel.svelte';
	import TimeChart from './TimeChart.svelte';
	import { CHART } from './chart.js';
	import { bytes } from './format.js';

	type Props = { ts: number[]; s: Series['series']; sample: LatestSample | null; band: boolean };
	let { ts, s, sample, band }: Props = $props();

	const yMax = $derived(Math.max(0, ...(s.mem_total ?? []).filter((x): x is number => x != null)));
</script>

<ChartPanel title={t('servers.metric.memory')} value={sample ? bytes(sample.mem.used) : ''}>
	<TimeChart
		{ts}
		fmt={bytes}
		yMax={yMax || undefined}
		series={[
			{ label: t('servers.chart.used'), values: s.mem_used ?? [], color: CHART[0] },
			{ label: t('servers.chart.cached'), values: s.mem_cached ?? [], color: CHART[1] },
			{ label: t('servers.chart.swap'), values: s.swap_used ?? [], color: CHART[2] },
			...(band
				? [
						{
							label: t('servers.chart.max'),
							values: s.mem_used_max ?? [],
							color: CHART[0],
							bandOf: 0
						}
					]
				: [])
		]}
	/>
</ChartPanel>
