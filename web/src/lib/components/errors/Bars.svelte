<script lang="ts">
	// Hourly event counts as bars. Hover shows the exact count and hour of the bar under the pointer;
	// the tip stays inside the chart. `compact` is the table sparkline: no axes.
	import type { Histogram } from '#lib/api/types/errors.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { clock } from './format.js';
	import { formatNumber } from '#lib/utils/format.js';
	import { formatDay } from '#lib/utils/time.js';

	type Props = { hist: Histogram; compact?: boolean; label: string };
	let { hist, compact = false, label }: Props = $props();

	const max = $derived(Math.max(1, ...hist.n));
	const total = $derived(hist.n.reduce((a, b) => a + b, 0));
	let hover = $state<number | null>(null);
	let box = $state<HTMLDivElement>();
	// The chart's viewport rectangle: the tip is `fixed`, so a table's overflow box cannot cut it off.
	let rect = $state<DOMRect | null>(null);

	function handleMove(e: PointerEvent) {
		if (!box || !hist.n.length) return;
		const r = box.getBoundingClientRect();
		rect = r;
		const i = Math.floor(((e.clientX - r.left) / r.width) * hist.n.length);
		hover = Math.min(hist.n.length - 1, Math.max(0, i));
	}
	const tipLeft = $derived(
		hover === null ? 0 : Math.min(85, Math.max(15, ((hover + 0.5) / hist.n.length) * 100))
	);
	const tipX = $derived(rect ? rect.left + (rect.width * tipLeft) / 100 : 0);
	const mid = $derived(hist.ts_ms[Math.floor(hist.ts_ms.length / 2)]);
	// Bars wider than an hour (7 and 30 day charts) cover a span: the tip names its end too.
	const wide = $derived(hist.step_s > 3600);
	const stamp = (ms: number) => `${formatDay(ms)} ${clock(ms)}`;
</script>

<svelte:window onscrollcapture={() => (hover = null)} />

<div class="relative">
	{#if !compact}
		<div class="mb-1 font-mono text-xs text-text-muted tabular-nums">{formatNumber(max)}</div>
	{/if}
	<div
		bind:this={box}
		role="img"
		aria-label="{label}: {formatNumber(total)}"
		class="flex items-end gap-px {compact ? 'h-7' : 'h-32 border-b border-chart-grid'}"
		onpointermove={handleMove}
		onpointerleave={() => (hover = null)}
	>
		{#each hist.n as n, i (hist.ts_ms[i])}
			<div
				class="min-h-px flex-1 rounded-t-xs {n ? 'bg-brand-blue' : 'bg-track'} {hover === i
					? 'brightness-125'
					: hover !== null
						? 'opacity-60'
						: ''}"
				style:height="{n ? Math.max(6, (n / max) * 100) : 4}%"
			></div>
		{/each}
	</div>
	{#if !compact && hist.ts_ms.length}
		<div class="mt-1 flex justify-between font-mono text-xs text-text-muted">
			<span>{stamp(hist.ts_ms[0])}</span>
			<span>{wide ? formatDay(mid) : clock(mid)}</span>
			<span>{t('errors.time.now')}</span>
		</div>
	{/if}
	{#if hover !== null && rect}
		<div
			class="pointer-events-none fixed z-50 -translate-x-1/2 rounded-md border border-border-strong bg-surface-raised px-2 py-1 text-xs whitespace-nowrap {compact
				? '-translate-y-full'
				: ''}"
			style:left="{tipX}px"
			style:top="{compact ? rect.top - 4 : rect.top}px"
		>
			<span class="font-medium tabular-nums">{formatNumber(hist.n[hover])}</span>
			<span class="text-text-tertiary">
				· {stamp(hist.ts_ms[hover])}{#if wide}
					– {stamp(hist.ts_ms[hover] + hist.step_s * 1000)}{/if}
			</span>
		</div>
	{/if}
</div>
