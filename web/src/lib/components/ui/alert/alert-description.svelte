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
	data-slot="alert-description"
	class={cn(
		'text-[0.8125rem] leading-5 text-text-primary [&_a]:text-link [&_a]:hover:underline',
		className
	)}
	{...restProps}
>
	{@render children?.()}
</div>
