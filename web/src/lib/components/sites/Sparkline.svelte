<script lang="ts">
	// DESIGN.md "Sparkline": 1.5px line, no axes, a dot on the last point; `max` is shared by the
	// table so rows compare honestly. Gaps (null) break the line.
	import { sparkPaths } from './chart.js';

	type Props = {
		ms: (number | null)[];
		max: number;
		color: string;
		width?: number;
		height?: number;
	};
	let { ms, max, color, width = 72, height = 22 }: Props = $props();
	const p = $derived(sparkPaths(ms, max, width, height));
</script>

<svg
	{width}
	{height}
	viewBox="0 0 {width} {height}"
	class="shrink-0 overflow-visible"
	aria-hidden="true"
>
	<path d={p.d} fill="none" stroke={color} stroke-width="1.5" stroke-linejoin="round" />
	{#if p.last}<circle cx={p.last[0]} cy={p.last[1]} r="2" fill={color} />{/if}
</svg>
