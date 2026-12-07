<script lang="ts">
	import { formatStamp } from '#lib/utils/time.js';
	import { Button } from '#lib/components/ui/button/index.js';
	// TimeChart: uPlot loaded on demand, shared cursor across the page's charts, tooltip and a
	// toggling legend for 2+ series (docs/design/app.md "Charts (uPlot)").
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
	let tip = $state<{
		x: number;
		time: number;
		rows: { label: string; color: string; v: string }[];
	}>();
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
		tip = {
			x: u.cursor.left,
			time: ts[i],
			rows: series
				.map((s, k) => ({ s, k }))
				.filter(({ s, k }) => s.bandOf == null && !hidden[k])
				.map(({ s }) => ({
					label: s.label,
					color: s.color,
					v: fmtAt(s.values[i])
				}))
		};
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
				syncKey: 'server',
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
		{#if tip}
			<div
				class="pointer-events-none absolute top-2 z-10 min-w-36 rounded-md border border-border-default bg-surface-raised px-3 py-2 text-xs shadow-lg"
				style:left="{Math.min(tip.x + 64, width - 160)}px"
			>
				<div class="mb-1 text-text-tertiary">{formatStamp(tip.time)}</div>
				{#each tip.rows as r (r.label)}
					<div class="flex items-center gap-2">
						<span class="size-2 rounded-[2px]" style:background={r.color}></span>
						<span class="flex-1 text-text-secondary">{r.label}</span>
						<span class="tabular-nums">{r.v}</span>
					</div>
				{/each}
			</div>
		{/if}
	{/if}
	{#if legend.length > 1}
		<div class="mt-2 flex flex-wrap gap-4 text-xs">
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
					</Button>
				{/if}
			{/each}
		</div>
	{/if}
</div>
