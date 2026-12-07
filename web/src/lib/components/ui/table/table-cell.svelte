<script lang="ts">
	import { cn, type WithElementRef } from '#lib/utils.js';
	import type { HTMLTdAttributes } from 'svelte/elements';

	let {
		ref = $bindable(null),
		class: className,
		children,
		...restProps
	}: WithElementRef<HTMLTdAttributes> = $props();
</script>

<td
	bind:this={ref}
	data-slot="table-cell"
	class={cn(
		'h-11 px-3.5 align-middle whitespace-nowrap tabular-nums first:pl-5 last:pr-5',
		className
	)}
	{...restProps}
>
	{@render children?.()}
</td>
