<script lang="ts">
	// DESIGN.md "Uptime bar": one segment per UTC day with a hover tooltip.
	import type { UptimeDay } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { dayTone, toneColor } from './chart.js';
	import { duration, latency, pct, utcDay } from './format.js';

	/** `compact`: 20px high, no day labels (the sites list). */
	type Props = { days: UptimeDay[]; compact?: boolean };
	let { days, compact = false }: Props = $props();
	let hover = $state<number | null>(null);
	// Viewport point above the hovered segment: the tip is `fixed`, so the table's overflow box
	// (overflow-x-auto clips vertically too) cannot cut it off.
	let anchor = $state<{ x: number; y: number } | null>(null);
	const cur = $derived(hover == null ? null : days[hover]);

	function handleEnter(e: MouseEvent & { currentTarget: HTMLElement }, i: number) {
		const r = e.currentTarget.getBoundingClientRect();
		hover = i;
		anchor = { x: r.left + r.width / 2, y: r.top };
	}
</script>

<svelte:window onscrollcapture={() => (hover = null)} />

<div class="relative">
	<!-- Segments shrink to fit: 90 of them with 2 px each and 2 px gaps need about 360 px, wider than the
	     sites list's column, and a minimum width pushed the bars over the next columns. Past 30 segments
	     the gap is 1 px, so each segment keeps about 1 px even in that column. -->
	<div
		class="flex items-stretch {days.length > 30 ? 'gap-px' : 'gap-0.5'} {compact ? 'h-5' : 'h-7'}"
		role="list"
		onmouseleave={() => (hover = null)}
	>
		{#each days as d, i (d.day)}
			{@const tone = dayTone(d)}
			<span
				role="listitem"
				aria-label="{utcDay(d.day)}: {pct(d.pct)}%"
				class="min-w-0 flex-1 rounded-xs hover:brightness-125"
				class:opacity-60={d.partial}
				style:background={tone ? toneColor[tone] : 'var(--color-track)'}
				onmouseenter={(e) => handleEnter(e, i)}
			></span>
		{/each}
	</div>
	{#if cur && anchor}
		<div
			class="pointer-events-none fixed z-50 w-max -translate-x-1/2 -translate-y-full rounded-md border border-border-strong bg-surface-raised px-2.5 py-1.5 text-xs"
			style:left="{anchor.x}px"
			style:top="{anchor.y - 8}px"
		>
			<div class="text-text-tertiary">{utcDay(cur.day)}</div>
			<div class="tabular-nums">
				{cur.pct == null ? t('sites.uptime.no_data') : t('sites.uptime.pct', { pct: pct(cur.pct) })}
				{#if cur.avg_ms != null}· {latency(cur.avg_ms)}{/if}
			</div>
			{#if cur.maintenance_s > 0}
				<div class="tabular-nums">
					{t('sites.uptime.maintenance', { d: duration(cur.maintenance_s * 1000) })}
				</div>
			{/if}
			{#if cur.partial}<div class="text-text-muted">{t('sites.uptime.partial')}</div>{/if}
		</div>
	{/if}
	{#if !compact}
		<div class="mt-2 flex justify-between text-xs text-text-muted">
			<span>{t('sites.uptime.days_ago', { n: days.length })}</span>
			<span>{t('sites.uptime.today')}</span>
		</div>
	{/if}
</div>
