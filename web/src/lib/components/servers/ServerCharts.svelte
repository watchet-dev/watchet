<script lang="ts">
	// Metric charts of one server for a range (stage-3 spec §7). Auto-refresh every 30 s; the 1 h
	// range is live: it appends raw samples polled every 5 s.
	import { untrack } from 'svelte';
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { LatestSample, MetricField, Series } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import ChartPanel from './ChartPanel.svelte';
	import TimeChart from './TimeChart.svelte';
	import { CHART } from './chart.js';
	import { bytes, num, rate } from './format.js';
	import { appendSeries, RANGE_MS, type Range } from './metrics.js';

	type Props = {
		slug: string;
		id: string;
		range: Range;
		sample: LatestSample | null;
		limits: { cpu: number | null; load: number | null };
	};
	let { slug, id, range, sample, limits }: Props = $props();

	const FIELDS: MetricField[] = [
		'cpu',
		'cpu_max',
		'load1',
		'load5',
		'load15',
		'mem_used',
		'mem_total',
		'mem_cached',
		'swap_used',
		'net_rx',
		'net_tx',
		'disk_read',
		'disk_write'
	];
	const path = $derived(ws(slug, `/servers/${id}/metrics`));
	const isLive = $derived(range === '1h');
	let cur: Series | undefined;

	const metrics = poll(
		async (signal) => {
			const to = Date.now();
			const from = to - RANGE_MS[range];
			const last = cur?.ts_ms.at(-1);
			if (isLive && cur?.res === 'raw' && last != null) {
				const q = { from: last + 1, to, res: 'raw', fields: FIELDS.join(',') };
				const next = await api.get<Series>(path, { query: q, signal });
				return (cur = appendSeries(cur, next, from));
			}
			const q = { from, to, res: 'auto', fields: FIELDS.join(',') };
			return (cur = await api.get<Series>(path, { query: q, signal }));
		},
		untrack(() => (range === '1h' ? 5000 : 30_000))
	);
	$effect(() => metrics.start());

	const s = $derived(metrics.data?.series ?? {});
	const ts = $derived(metrics.data?.ts_ms ?? []);
	const v = (f: MetricField) => s[f] ?? [];
	const memMax = $derived(Math.max(0, ...v('mem_total').filter((x): x is number => x != null)));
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
		<ChartPanel title={t('servers.metric.memory')} value={sample ? bytes(sample.mem.used) : ''}>
			<TimeChart
				{ts}
				fmt={bytes}
				yMax={memMax || undefined}
				series={[
					{ label: t('servers.chart.used'), values: v('mem_used'), color: CHART[0] },
					{ label: t('servers.chart.cached'), values: v('mem_cached'), color: CHART[1] },
					{ label: t('servers.chart.swap'), values: v('swap_used'), color: CHART[2] }
				]}
			/>
		</ChartPanel>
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
	</div>
{/if}
