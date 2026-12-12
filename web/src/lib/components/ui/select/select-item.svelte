<script lang="ts">
	// DESIGN.md "Select listbox" option: 32 px, 6 px radius, body-sm text-secondary; highlighted
	// fill-hover; selected text-primary with a brand-blue check at the right.
	import { Select as SelectPrimitive } from 'bits-ui';
	import CheckIcon from '@lucide/svelte/icons/check';
	import { cn, type WithoutChild } from '#lib/utils.js';

	let {
		ref = $bindable(null),
		class: className,
		value,
		label,
		children: childrenProp,
		...restProps
	}: WithoutChild<SelectPrimitive.ItemProps> = $props();
</script>

<SelectPrimitive.Item
	bind:ref
	{value}
	{label}
	data-slot="select-item"
	class={cn(
		"relative flex h-8 w-full cursor-pointer items-center gap-2 rounded-md pr-8 pl-2 text-[0.8125rem] text-text-secondary outline-none select-none data-disabled:pointer-events-none data-disabled:text-text-disabled data-highlighted:bg-fill-hover data-highlighted:text-text-primary data-selected:text-text-primary [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
		className
	)}
	{...restProps}
>
	{#snippet children({ selected, highlighted })}
		<span class="pointer-events-none absolute right-2 flex size-4 items-center justify-center">
			{#if selected}<CheckIcon class="text-brand-blue" />{/if}
		</span>
		<span class="flex min-w-0 flex-1 gap-2 truncate">
			{#if childrenProp}
				{@render childrenProp({ selected, highlighted })}
			{:else}
				{label || value}
			{/if}
		</span>
	{/snippet}
</SelectPrimitive.Item>
