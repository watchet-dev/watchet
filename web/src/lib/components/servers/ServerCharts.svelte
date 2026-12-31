<script lang="ts">
	// Metric charts of one server for a window. Auto-refresh every 30 s; the 1 h
	// preset on raw samples is live: it appends raw samples polled every 5 s.
	import { untrack } from 'svelte';
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type {
		LatestFan,
		LatestSample,
		LatestTemp,
		MetricField,
		Series
	} from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import ChartPanel from './ChartPanel.svelte';
	import FanChart from './FanChart.svelte';
	import MemoryChart from './MemoryChart.svelte';
	import SwapChart from './SwapChart.svelte';
	import TemperatureChart from './TemperatureChart.svelte';
	import TimeChart from './TimeChart.svelte';
	import UptimeChart from './UptimeChart.svelte';
	import { CHART } from './chart.js';
	import { num, rate } from './format.js';
	import { appendSeries } from './metrics.js';
	import { isLive, metricsQuery, type View } from './range.js';

	type Props = {
		slug: string;
		id: string;
		view: View;
		sample: LatestSample | null;
		temps: LatestTemp[];
		fans: LatestFan[];
		limits: {
			cpu: number | null;
			load: number | null;
			swap: number | null;
			cpuTemp: number | null;
			diskTemp: number | null;
		};
	};
	let { slug, id, view, sample, temps, fans, limits }: Props = $props();

	const FIELDS: MetricField[] = [
		'cpu',
		'cpu_max',
		'load1',
		'load5',
		'load15',
		'mem_used',
		'mem_used_max',
		'mem_total',
		'mem_cached',
		'swap_used',
		'swap_total',
		'net_rx',
		'net_tx',
		'disk_read',
		'disk_write',
		'uptime_s'
	];
	const path = $derived(ws(slug, `/servers/${id}/metrics`));
	let cur: Series | undefined;

	const metrics = poll(
		async (signal) => {
			const q = metricsQuery(view, Date.now(), FIELDS, cur);
			const next = await api.get<Series>(path, { query: q.query, signal });
			return (cur = q.append && cur ? appendSeries(cur, next, q.from) : next);
		},
		untrack(() => (isLive(view) ? 5000 : 30_000))
	);
	$effect(() => metrics.start());

	const s = $derived(metrics.data?.series ?? {});
	const ts = $derived(metrics.data?.ts_ms ?? []);
	const v = (f: MetricField) => s[f] ?? [];
	const tierBand = $derived(metrics.data != null && metrics.data.res !== 'raw');
	const pctFmt = (x: number) => `${Math.round(x)}%`;
	const load = (x: number) => num(x, 2);
</script>

{#if metrics.error && !metrics.data}
	<ErrorState error={metrics.error} onretry={metrics.refresh} />
{:else if !metrics.data}
	<div class="grid grid-cols-2 gap-4">
		{#each [1, 2, 3, 4] as i (i)}<Skeleton class="h-[17.5rem] rounded-xl" />{/each}
	</div>
{:else}
	<div class="grid grid-cols-2 gap-4">
		<ChartPanel title={t('servers.metric.cpu')} value={num(sample?.cpu)} unit="%">
			<TimeChart
				{ts}
				fmt={pctFmt}
				yMax={100}
				threshold={limits.cpu == null
					? undefined
					: { value: limits.cpu, label: t('servers.chart.alert', { v: `${limits.cpu}%` }) }}
				series={[
					{ label: t('servers.chart.avg'), values: v('cpu'), color: CHART[0] },
					...(tierBand
						? [{ label: t('servers.chart.max'), values: v('cpu_max'), color: CHART[0], bandOf: 0 }]
						: [])
				]}
			/>
		</ChartPanel>
		<MemoryChart {ts} {s} {sample} band={tierBand} />
		<ChartPanel
			title={t('servers.metric.load')}
			info={t('servers.metric.load_info')}
			value={num(sample?.load[0], 2)}
		>
			<TimeChart
				{ts}
				fmt={load}
				threshold={limits.load == null
					? undefined
					: { value: limits.load, label: t('servers.chart.alert', { v: num(limits.load, 1) }) }}
				series={[
					{ label: t('servers.chart.load1'), values: v('load1'), color: CHART[0] },
					{ label: t('servers.chart.load5'), values: v('load5'), color: CHART[1] },
					{ label: t('servers.chart.load15'), values: v('load15'), color: CHART[2] }
				]}
			/>
		</ChartPanel>
		<SwapChart {ts} {s} {sample} limit={limits.swap} />
		<ChartPanel
			title={t('servers.metric.network')}
			value={sample ? rate(sample.net.rx + sample.net.tx) : ''}
		>
			<TimeChart
				{ts}
				fmt={rate}
				series={[
					{ label: t('servers.chart.rx'), values: v('net_rx'), color: CHART[0] },
					{ label: t('servers.chart.tx'), values: v('net_tx'), color: CHART[2] }
				]}
			/>
		</ChartPanel>
		<ChartPanel
			title={t('servers.metric.diskio')}
			value={sample ? rate(sample.diskio.read + sample.diskio.write) : ''}
		>
			<TimeChart
				{ts}
				fmt={rate}
				series={[
					{ label: t('servers.chart.read'), values: v('disk_read'), color: CHART[0] },
					{ label: t('servers.chart.write'), values: v('disk_write'), color: CHART[3] }
				]}
			/>
		</ChartPanel>
		<UptimeChart {ts} {s} {sample} />
		<TemperatureChart
			{slug}
			{id}
			{view}
			{temps}
			since={ts[0]}
			limits={{ cpu: limits.cpuTemp, disk: limits.diskTemp }}
		/>
		<FanChart {slug} {id} {view} {fans} since={ts[0]} />
	</div>
{/if}
