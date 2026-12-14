<script lang="ts">
	// Uptime chart: time since boot; a drop marks a reboot.
	import type { LatestSample, Series } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ChartPanel from './ChartPanel.svelte';
	import TimeChart from './TimeChart.svelte';
	import { CHART } from './chart.js';
	import { duration } from './format.js';

	type Props = { ts: number[]; s: Series['series']; sample: LatestSample | null };
	let { ts, s, sample }: Props = $props();

	const fmt = (x: number) => duration(x, 1);
</script>

<ChartPanel
	title={t('servers.metric.uptime')}
	info={t('servers.metric.uptime_info')}
	value={sample ? duration(sample.uptime_s, 1) : ''}
>
	<TimeChart
		{ts}
		{fmt}
		series={[{ label: t('servers.metric.uptime'), values: s.uptime_s ?? [], color: CHART[1] }]}
	/>
</ChartPanel>
