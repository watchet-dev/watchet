<script lang="ts">
	// Meter (docs/design/app.md): 4 px track, chart-1 fill that turns warning over the threshold.
	type Props = { value: number | null; label?: string; warn?: boolean; muted?: boolean };
	let { value, label = '', warn = false, muted = false }: Props = $props();
	const w = $derived(Math.max(0, Math.min(100, value ?? 0)));
</script>

<div class="min-w-0">
	<div class="mb-1 flex items-baseline justify-between gap-2 text-xs">
		<span class="truncate text-text-tertiary">{label}</span>
		<span
			class="tabular-nums {muted
				? 'text-text-tertiary'
				: warn
					? 'text-warning'
					: 'text-text-primary'}"
		>
			{value == null ? '—' : `${Math.round(value)}%`}
		</span>
	</div>
	<div class="h-1 overflow-hidden rounded-full bg-track">
		<div
			class="h-full rounded-full {muted ? 'bg-neutral' : warn ? 'bg-warning' : 'bg-chart-1'}"
			style:width="{w}%"
		></div>
	</div>
</div>
