<script lang="ts">
	import { formatStamp, userTz } from '#lib/utils/time.js';
	import { Button } from '#lib/components/ui/button/index.js';
	// TimeChart: uPlot loaded on demand, a toggling legend for 2+ series (docs/design/app.md
	// "Charts (uPlot)"). The values under the cursor show in a label in the strip above the plot area: it
	// follows the cursor horizontally and never covers a line. A label wider than the chart wraps and grows upward.
	import 'uplot/dist/uPlot.min.css';
	import type uPlot from 'uplot';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { untrack } from 'svelte';
	import { chartData, chartOptions, type ChartSeries, type Threshold } from './chart.js';

	type Props = {
		ts: number[];
		series: ChartSeries[];
		fmt: (v: number) => string;
		yMax?: number;
		threshold?: Threshold | Threshold[];
		height?: number;
		/** How many lines show at first; the legend turns the rest on. */
		visible?: number;
	};
	let { ts, series, fmt, yMax, threshold, height = 200, visible = Infinity }: Props = $props();

	let host = $state<HTMLDivElement>();
	let width = $state(0);
	let tip = $state<{ time: number; values: string[]; x: number; bottom: number }>();
	let tipWidth = $state(0);
	let hidden = $state<Record<number, boolean>>(
		untrack(() =>
			Object.fromEntries(
				series.flatMap((s, i) => (i >= visible && s.bandOf == null ? [[i, true]] : []))
			)
		)
	);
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
			time: ts[i],
			values: series.map((s) => fmtAt(s.values[i])),
			x: u.over.offsetLeft + u.cursor.left,
			bottom: u.over.offsetTop - 4
		};
	}
	// Right of the cursor; left of it when the label would run past the right edge.
	const tipLeft = $derived(
		tip ? (tip.x + 10 + tipWidth > width ? Math.max(0, tip.x - 10 - tipWidth) : tip.x + 10) : 0
	);

	// (Re)build when the series set or the language of the axis changes; plain data updates go through setData.
	const thresholds = $derived(threshold ? [threshold].flat() : []);
	const shape = $derived(
		`${i18n.lang}|${series.map((s) => s.label).join('|')}|${yMax}|${thresholds.map((x) => `${x.value} ${x.label}`).join()}|${height}`
	);
	$effect(() => {
		void shape;
		if (!host || !ready || empty) return;
		let dead = false;
		const el = host;
		void import('uplot').then(({ default: U }) => {
			if (dead) return;
			plot?.destroy();
			const tz = userTz();
			const opts = chartOptions({
				width,
				height,
				series,
				fmt,
				yMax,
				thresholds,
				onCursor: handleCursor
			});
			// The axis in the zone of the account, as the hover label and the custom range.
			if (tz) opts.tzDate = (ts) => U.tzDate(new Date(ts * 1000), tz);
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
		// Read before the check: `plot` is set later and untracked, so the effect would never run again without them.
		const size = { width, height };
		if (plot && size.width > 0) plot.setSize(size);
	});

	function handleToggle(k: number) {
		hidden = { ...hidden, [k]: !hidden[k] };
		plot?.setSeries(k + 1, { show: !hidden[k] });
	}
</script>

{#snippet swatch(s: ChartSeries)}
	<span
		class="size-2 rounded-[2px] border"
		style:border-color={s.color}
		style:background={s.dashed ? 'transparent' : s.color}
	></span>
{/snippet}

<div class="relative" bind:clientWidth={width}>
	{#if empty}
		<div
			class="flex items-center justify-center text-[0.8125rem] text-text-tertiary"
			style:height="{height}px"
		>
			{t('servers.chart.no_data')}
		</div>
	{:else}
		<div bind:this={host} onmouseleave={() => (tip = undefined)} role="presentation"></div>
	{/if}
	{#if tip}
		<div
			class="pointer-events-none absolute z-10 flex w-max -translate-y-full flex-wrap items-center gap-x-3 rounded-md border border-border-subtle bg-surface-raised px-2 py-0.5 text-xs whitespace-nowrap shadow-sm"
			style:left="{tipLeft}px"
			style:top="{tip.bottom}px"
			style:max-width="{width}px"
			bind:clientWidth={tipWidth}
		>
			<span class="text-text-tertiary tabular-nums">{formatStamp(tip.time)}</span>
			{#each series as s, k (s.label)}
				{#if s.bandOf == null && !hidden[k]}
					<span class="flex items-center gap-1.5">
						{@render swatch(s)}
						{#if legend.length > 1}<span class="text-text-secondary">{s.label}</span>{/if}
						<span class="text-text-primary tabular-nums">{tip.values[k]}</span>
					</span>
				{/if}
			{/each}
		</div>
	{/if}
	{#if legend.length > 1}
		<div class="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
			{#each series as s, k (s.label)}
				{#if s.bandOf == null}
					<Button
						variant="ghost"
						size="xs"
						aria-pressed={!hidden[k]}
						class={hidden[k] ? 'text-text-disabled' : ''}
						onclick={() => handleToggle(k)}
					>
						{@render swatch(s)}{s.label}
					</Button>
				{/if}
			{/each}
		</div>
	{/if}
</div>
