<script lang="ts">
	import { cn, type WithElementRef } from '#lib/utils.js';
	import type { HTMLAttributes } from 'svelte/elements';

	let {
		ref = $bindable(null),
		class: className,
		children,
		...restProps
	}: WithElementRef<HTMLAttributes<HTMLTableRowElement>> = $props();
</script>

<tr
	bind:this={ref}
	data-slot="table-row"
	class={cn(
		'border-b border-border-subtle transition-colors duration-100 hover:bg-fill-hover data-[state=selected]:bg-surface-selected data-[state=selected]:shadow-[inset_2px_0_0_var(--color-brand-blue)]',
		className
	)}
	{...restProps}
>
	{@render children?.()}
</tr>
