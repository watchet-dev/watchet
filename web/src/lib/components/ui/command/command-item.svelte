<script lang="ts">
	// DESIGN.md "Select listbox" option: 32 px, the keyboard or mouse one filled, the picked one
	// (`checked`) with a brand-blue check at the right.
	import { Command as CommandPrimitive } from 'bits-ui';
	import CheckIcon from '@lucide/svelte/icons/check';
	import { cn, type WithoutChild } from '#lib/utils.js';

	let {
		ref = $bindable(null),
		class: className,
		checked = false,
		children,
		...restProps
	}: WithoutChild<CommandPrimitive.ItemProps> & { checked?: boolean } = $props();
</script>

<CommandPrimitive.Item
	bind:ref
	data-slot="command-item"
	class={cn(
		'flex h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-[0.8125rem] text-text-secondary outline-none select-none data-disabled:pointer-events-none data-disabled:text-text-disabled data-selected:bg-fill-hover data-selected:text-text-primary',
		checked && 'text-text-primary',
		className
	)}
	{...restProps}
>
	<span class="min-w-0 flex-1 truncate">{@render children?.()}</span>
	{#if checked}<CheckIcon class="size-4 shrink-0 text-brand-blue" />{/if}
</CommandPrimitive.Item>
