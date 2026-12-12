<script lang="ts">
	// DESIGN.md "Textarea": the input's colors and states, 8x10 px padding, 80 px min height,
	// vertical resize only, scrolls past 320 px.
	import { cn, type WithElementRef, type WithoutChildren } from '#lib/utils.js';
	import type { HTMLTextareaAttributes } from 'svelte/elements';
	import { inputBase } from '#lib/components/ui/input/index.js';

	let {
		ref = $bindable(null),
		value = $bindable(),
		mono = false,
		class: className,
		'data-slot': dataSlot = 'textarea',
		...restProps
	}: WithoutChildren<WithElementRef<HTMLTextareaAttributes>> & { mono?: boolean } = $props();
</script>

<textarea
	bind:this={ref}
	data-slot={dataSlot}
	class={cn(
		inputBase,
		'block max-h-80 min-h-20 resize-y px-2.5 py-2 leading-5',
		mono && 'font-mono text-[0.8125rem]',
		className
	)}
	bind:value
	{...restProps}></textarea>
