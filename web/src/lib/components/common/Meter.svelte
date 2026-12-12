<script lang="ts">
	// Usage bar with thresholds (mockup L `.meter`): blue below `warn`, warning from `warn`, danger
	// from `crit`. Values are percentages 0–100.
	import { cn } from '#lib/utils.js';
	import { formatNumber } from '#lib/utils/format.js';

	type Props = {
		label?: string;
		value: number | null;
		warn?: number;
		crit?: number;
		detail?: string;
	};
	let { label, value, warn = 80, crit = 90, detail }: Props = $props();

	const pct = $derived(value === null ? 0 : Math.max(0, Math.min(100, value)));
	const fill = $derived(
		value === null
			? ''
			: value >= crit
				? 'bg-danger'
				: value >= warn
					? 'bg-warning'
					: 'bg-brand-blue'
	);
</script>

<div class="flex min-w-0 flex-col gap-1.5">
	{#if label}
		<div class="flex text-xs text-text-tertiary">
			{label}
			<span class="ml-auto text-text-primary tabular-nums">
				{detail ?? (value === null ? '—' : `${formatNumber(value)}%`)}
			</span>
		</div>
	{/if}
	<div
		class="h-[0.3125rem] overflow-hidden rounded bg-track"
		role="meter"
		aria-label={label}
		aria-valuemin={0}
		aria-valuemax={100}
		aria-valuenow={value ?? undefined}
	>
		<i class={cn('block h-full rounded', fill)} style:width="{pct}%"></i>
	</div>
</div>
