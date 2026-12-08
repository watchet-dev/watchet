<script lang="ts">
	import { cn, type WithElementRef } from '#lib/utils.js';
	import type { HTMLThAttributes } from 'svelte/elements';

	let {
		ref = $bindable(null),
		class: className,
		children,
		...restProps
	}: WithElementRef<HTMLThAttributes> = $props();
</script>

<th
	bind:this={ref}
	data-slot="table-head"
	class={cn(
		'h-9.5 px-3.5 text-left align-middle text-xs font-medium whitespace-nowrap text-text-tertiary first:pl-5 last:pr-5',
		className
	)}
	{...restProps}
>
	{@render children?.()}
</th>
