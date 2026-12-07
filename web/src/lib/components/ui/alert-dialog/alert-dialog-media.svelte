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
	data-slot="alert-dialog-media"
	class={cn(
		"mb-2 inline-flex size-10 items-center justify-center rounded-lg border border-border-subtle bg-surface *:[svg:not([class*='size-'])]:size-5",
		className
	)}
	{...restProps}
>
	{@render children?.()}
</div>
