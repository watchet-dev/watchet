<script lang="ts">
	import { cn, type WithElementRef } from '#lib/utils.js';
	import type { HTMLAttributes } from 'svelte/elements';

	let {
		ref = $bindable(null),
		class: className,
		children,
		...restProps
	}: WithElementRef<HTMLAttributes<HTMLDivElement>> = $props();
</script>

<div
	bind:this={ref}
	data-slot="card-header"
	class={cn(
		'grid auto-rows-min items-start gap-1 px-5 pt-4 pb-3 has-data-[slot=card-action]:grid-cols-[1fr_auto]',
		className
	)}
	{...restProps}
>
	{@render children?.()}
</div>
