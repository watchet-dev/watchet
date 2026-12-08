<script lang="ts">
	// DESIGN.md "Uptime bar": one segment per UTC day with a hover tooltip.
	import type { UptimeDay } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { dayTone, toneColor } from './chart.js';
	import { latency, pct, utcDay } from './format.js';

	/** `compact`: 20px high, no day labels (the sites list). */
	type Props = { days: UptimeDay[]; compact?: boolean };
	let { days, compact = false }: Props = $props();
	let hover = $state<number | null>(null);
	const cur = $derived(hover == null ? null : days[hover]);
</script>

<div class="relative">
	<div
		class="flex items-stretch gap-0.5 {compact ? 'h-5' : 'h-7'}"
		role="list"
		onmouseleave={() => (hover = null)}
	>
		{#each days as d, i (d.day)}
			{@const tone = dayTone(d)}
			<span
				role="listitem"
				aria-label="{utcDay(d.day)}: {pct(d.pct)}%"
				class="min-w-0.5 flex-1 rounded-xs hover:brightness-125"
				class:opacity-60={d.partial}
				style:background={tone ? toneColor[tone] : 'var(--color-track)'}
				onmouseenter={() => (hover = i)}
			></span>
		{/each}
	</div>
	{#if cur && hover != null}
		<div
			class="pointer-events-none absolute bottom-full z-10 mb-2 w-max -translate-x-1/2 rounded-md border border-border-strong bg-surface-raised px-2.5 py-1.5 text-xs"
			style:left="{((hover + 0.5) / days.length) * 100}%"
		>
			<div class="text-text-tertiary">{utcDay(cur.day)}</div>
			<div class="tabular-nums">
				{cur.pct == null ? t('sites.uptime.no_data') : t('sites.uptime.pct', { pct: pct(cur.pct) })}
				{#if cur.avg_ms != null}· {latency(cur.avg_ms)}{/if}
			</div>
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
