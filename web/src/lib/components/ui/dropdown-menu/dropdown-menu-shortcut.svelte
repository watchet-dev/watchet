<script lang="ts">
	import { cn, type WithElementRef } from '#lib/utils.js';
	import type { HTMLAttributes } from 'svelte/elements';

	let {
		ref = $bindable(null),
		class: className,
		children,
		...restProps
	}: WithElementRef<HTMLAttributes<HTMLSpanElement>> = $props();
</script>

<span
	bind:this={ref}
	data-slot="dropdown-menu-shortcut"
	class={cn(
		'ml-auto inline-flex h-[18px] items-center rounded-xs border border-border-default bg-surface-raised px-1 font-mono text-[11px] text-text-tertiary',
		className
	)}
	{...restProps}
>
	{@render children?.()}
</span>
