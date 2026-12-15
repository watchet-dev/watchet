<script lang="ts">
	// Swap chart: used and total, with the `swap` alert threshold (a % of total) as a line.
	import type { LatestSample, Series } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ChartPanel from './ChartPanel.svelte';
	import TimeChart from './TimeChart.svelte';
	import { CHART } from './chart.js';
	import { bytes, num } from './format.js';

	type Props = {
		ts: number[];
		s: Series['series'];
		sample: LatestSample | null;
		limit: number | null;
	};
	let { ts, s, sample, limit }: Props = $props();

	const total = $derived(
		Math.max(0, ...(s.swap_total ?? []).filter((x): x is number => x != null))
	);
	const threshold = $derived(
		limit == null || total <= 0
			? undefined
			: { value: (total * limit) / 100, label: t('servers.chart.alert', { v: `${limit}%` }) }
	);
</script>

<ChartPanel
	title={t('servers.metric.swap')}
	value={sample && sample.swap.total > 0 ? num(sample.swap.pct) : ''}
	unit="%"
>
	<TimeChart
		{ts}
		fmt={bytes}
		yMax={total || undefined}
		{threshold}
		series={[
			{ label: t('servers.chart.used'), values: s.swap_used ?? [], color: CHART[2] },
			{ label: t('servers.chart.total'), values: s.swap_total ?? [], color: CHART[4] }
		]}
	/>
</ChartPanel>
