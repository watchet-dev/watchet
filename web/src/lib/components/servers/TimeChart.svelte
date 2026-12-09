<script lang="ts">
	import { formatStamp } from '#lib/utils/time.js';
	import { Button } from '#lib/components/ui/button/index.js';
	// TimeChart: uPlot loaded on demand, a toggling legend for 2+ series (docs/design/app.md
	// "Charts (uPlot)"). The values under the cursor show in the row below the plot, never over it.
	import 'uplot/dist/uPlot.min.css';
	import type uPlot from 'uplot';
	import { t } from '#lib/i18n/index.svelte.js';
	import { chartData, chartOptions, type ChartSeries } from './chart.js';
	import {} from './format.js';

	type Props = {
		ts: number[];
		series: ChartSeries[];
		fmt: (v: number) => string;
		yMax?: number;
		threshold?: { value: number; label: string };
		height?: number;
	};
	let { ts, series, fmt, yMax, threshold, height = 200 }: Props = $props();

	let host = $state<HTMLDivElement>();
	let width = $state(0);
	let tip = $state<{ time: number; values: string[] }>();
	let hidden = $state<Record<number, boolean>>({});
	let plot: uPlot | null = null;

	const empty = $derived(!series.some((s) => s.values.some((v) => v != null)));
	const ready = $derived(width > 0);
	const legend = $derived(series.filter((s) => s.bandOf == null));

	const fmtAt = (x: number | null | undefined) => (x == null ? '—' : fmt(x));

	function handleCursor(u: uPlot) {
		const i = u.cursor.idx;
		if (i == null || u.cursor.left == null || u.cursor.left < 0) {
			tip = undefined;
			return;
		}
		tip = { time: ts[i], values: series.map((s) => fmtAt(s.values[i])) };
	}

	// (Re)build when the series set changes; plain data updates go through setData.
	const shape = $derived(
		`${series.map((s) => s.label).join('|')}|${yMax}|${threshold?.value}|${height}`
	);
	$effect(() => {
		void shape;
		if (!host || !ready || empty) return;
		let dead = false;
		const el = host;
		void import('uplot').then(({ default: U }) => {
			if (dead) return;
			plot?.destroy();
			const opts = chartOptions({
				width,
				height,
				series,
				fmt,
				yMax,
				threshold,
				onCursor: handleCursor
			});
			plot = new U(opts, chartData(ts, series), el);
			for (const [k, h] of Object.entries(hidden)) plot.setSeries(Number(k) + 1, { show: !h });
		});
		return () => {
			dead = true;
			plot?.destroy();
			plot = null;
		};
	});

	$effect(() => {
		const data = chartData(ts, series);
		plot?.setData(data);
	});

	$effect(() => {
		if (plot && width > 0) plot.setSize({ width, height });
	});

	function handleToggle(k: number) {
		hidden = { ...hidden, [k]: !hidden[k] };
		plot?.setSeries(k + 1, { show: !hidden[k] });
	}
</script>

<div class="relative" bind:clientWidth={width}>
	{#if empty}
		<div
			class="flex items-center justify-center text-[13px] text-text-tertiary"
			style:height="{height}px"
		>
			{t('servers.chart.no_data')}
		</div>
	{:else}
		<div bind:this={host} onmouseleave={() => (tip = undefined)} role="presentation"></div>
	{/if}
	<div class="mt-2 flex min-h-6 flex-wrap items-center gap-x-4 gap-y-1 text-xs">
		{#if legend.length > 1}
			{#each series as s, k (s.label)}
				{#if s.bandOf == null}
					<Button
						variant="ghost"
						size="xs"
						aria-pressed={!hidden[k]}
						class={hidden[k] ? 'text-text-disabled' : ''}
						onclick={() => handleToggle(k)}
					>
						<span class="size-2 rounded-[2px]" style:background={s.color}></span>{s.label}
						{#if tip && !hidden[k]}<span class="text-text-primary tabular-nums">
								{tip.values[k]}
							</span>{/if}
					</Button>
				{/if}
			{/each}
		{:else if tip && legend.length === 1}
			<span class="flex items-center gap-2 px-2">
				<span class="size-2 rounded-[2px]" style:background={legend[0].color}></span>
				<span class="text-text-secondary">{legend[0].label}</span>
				<span class="text-text-primary tabular-nums">{tip.values[series.indexOf(legend[0])]}</span>
			</span>
		{/if}
		{#if tip}<span class="ml-auto text-text-tertiary tabular-nums">
				{formatStamp(tip.time)}
			</span>{/if}
	</div>
</div>
