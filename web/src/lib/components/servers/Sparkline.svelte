<script lang="ts">
	// Sparkline (docs/design/app.md): 1.5 px line, no axes, a dot on the last point. Gaps (null)
	// break the line. `max` fixes the y scale so rows compare honestly.
	type Props = { values: (number | null)[]; max?: number; width?: number; height?: number };
	let { values, max, width = 120, height = 28 }: Props = $props();

	const geo = $derived.by(() => {
		const n = values.length;
		const nums = values.filter((v): v is number => v != null);
		if (n < 2 || nums.length === 0) return null;
		const top = max ?? Math.max(...nums, 1);
		const x = (i: number) => (i / (n - 1)) * (width - 4) + 2;
		const y = (v: number) => height - 2 - (Math.min(v, top) / top) * (height - 4);
		let d = '';
		let pen = false;
		let last: [number, number] | null = null;
		values.forEach((v, i) => {
			if (v == null) {
				pen = false;
				return;
			}
			last = [x(i), y(v)];
			d += `${pen ? 'L' : 'M'}${last[0].toFixed(1)},${last[1].toFixed(1)}`;
			pen = true;
		});
		return { d, last: last as [number, number] | null };
	});
</script>

<svg {width} {height} viewBox="0 0 {width} {height}" class="block" aria-hidden="true">
	{#if geo}
		<path d={geo.d} fill="none" stroke="var(--color-chart-1)" stroke-width="1.5" />
		{#if geo.last}
			<circle cx={geo.last[0]} cy={geo.last[1]} r="2" fill="var(--color-chart-1)" />
		{/if}
	{:else}
		<line
			x1="2"
			x2={width - 2}
			y1={height / 2}
			y2={height / 2}
			stroke="var(--color-track)"
			stroke-dasharray="2 3"
		/>
	{/if}
</svg>
