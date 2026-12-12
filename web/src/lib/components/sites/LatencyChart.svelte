<script lang="ts">
	// docs/design/app.md "Charts (uPlot)": response time, one series with an area fill, horizontal
	// grid only, down periods as danger bands at 8 %, gaps break the line.
	import { untrack } from 'svelte';
	import uPlot from 'uplot';
	import 'uplot/dist/uPlot.min.css';
	import type { Latency } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { latency } from './format.js';
	import { chartFont, uiScale } from '#lib/components/servers/chart.js';

	type Props = { data: Latency; height?: number };
	let { data, height = 240 }: Props = $props();

	let el = $state<HTMLDivElement>();
	let width = $state(0);
	const empty = $derived(!data.ms.some((v) => v != null));

	const BLUE = '#0091ff';
	const MUTED = '#858785';
	const GRID = '#ffffff0f';

	function opts(w: number): uPlot.Options {
		return {
			width: w,
			height,
			legend: { show: false },
			cursor: { y: false, points: { size: 6, stroke: '#080908', width: 2 } },
			scales: { x: { time: true }, y: { range: (_u, _min, max) => [0, Math.max(10, max * 1.1)] } },
			axes: [
				{ stroke: MUTED, font: chartFont(), grid: { show: false }, ticks: { show: false } },
				{
					stroke: MUTED,
					font: chartFont(),
					grid: { stroke: GRID, width: 1 },
					ticks: { show: false },
					size: 56 * uiScale(),
					values: (_u, vals) => vals.map((v) => latency(v))
				}
			],
			series: [
				{},
				{
					label: t('sites.chart.response'),
					stroke: BLUE,
					width: 1.5,
					spanGaps: false,
					points: { show: false },
					fill: (u) => {
						const g = u.ctx.createLinearGradient(0, u.bbox.top, 0, u.bbox.top + u.bbox.height);
						g.addColorStop(0, '#0091ff29');
						g.addColorStop(1, '#0091ff00');
						return g;
					}
				}
			],
			hooks: {
				drawClear: [
					(u) => {
						const ctx = u.ctx;
						ctx.save();
						ctx.fillStyle = '#dc655f14';
						for (const b of data.down) {
							const x0 = u.valToPos(b.from_ms / 1000, 'x', true);
							const x1 = u.valToPos(b.to_ms / 1000, 'x', true);
							ctx.fillRect(x0, u.bbox.top, Math.max(1, x1 - x0), u.bbox.height);
						}
						ctx.restore();
					}
				]
			}
		};
	}

	const aligned = (): uPlot.AlignedData => [data.ts_ms.map((ms) => ms / 1000), data.ms];

	// Built once per size; a poll only feeds new points through setData, so the chart does not blink.
	let plot: uPlot | null = null;
	$effect(() => {
		if (!el || width <= 0 || empty) return;
		void height;
		const host = el;
		const p = untrack(() => new uPlot(opts(width), aligned(), host));
		plot = p;
		return () => {
			p.destroy();
			plot = null;
		};
	});
	$effect(() => {
		const d = aligned();
		for (const b of data.down) void (b.from_ms + b.to_ms);
		plot?.setData(d);
	});
</script>

<div class="relative" style:height="{height}px" bind:clientWidth={width}>
	{#if empty}
		<div class="grid h-full place-items-center text-sm text-text-tertiary">
			{t('sites.chart.no_data')}
		</div>
	{:else}
		<div bind:this={el}></div>
	{/if}
</div>
