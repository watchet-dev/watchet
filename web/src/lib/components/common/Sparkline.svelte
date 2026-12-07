<script lang="ts">
	// Tiny trend line in plain SVG (no axes). `null` values are gaps.
	import { sparkPath } from './spark.js';

	type Props = {
		values: (number | null)[];
		width?: number;
		height?: number;
		/** Any CSS color; defaults to the chart blue. */
		color?: string;
		fill?: boolean;
		/** Fixed top of the scale (0..max), so rows of a table compare honestly. */
		max?: number;
		/** A dot on the last point. */
		dot?: boolean;
		label?: string;
	};
	let {
		values,
		width = 120,
		height = 28,
		color = 'var(--color-chart-1)',
		fill = true,
		max,
		dot = false,
		label
	}: Props = $props();

	const p = $derived(sparkPath(values, width, height, max));
</script>

<svg
	{width}
	{height}
	viewBox="0 0 {width} {height}"
	role={label ? 'img' : undefined}
	aria-label={label}
	aria-hidden={label ? undefined : 'true'}
	class="block overflow-visible"
>
	{#if fill && p.area}<path d={p.area} fill={color} fill-opacity="0.15" />{/if}
	{#if p.line}
		<path
			d={p.line}
			fill="none"
			stroke={color}
			stroke-width="1.5"
			stroke-linejoin="round"
			stroke-linecap="round"
		/>
	{/if}
	{#if dot && p.last}<circle cx={p.last[0]} cy={p.last[1]} r="2" fill={color} />{/if}
</svg>
