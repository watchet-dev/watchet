<script lang="ts">
	// DESIGN.md "Select" (closed): the input's colors and states, a 16 px chevron that turns 180°
	// while open.
	import { Select as SelectPrimitive } from 'bits-ui';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import { cn, type WithoutChild } from '#lib/utils.js';
	import { selectChevronClass, selectTriggerClass } from './variants.js';

	let {
		ref = $bindable(null),
		class: className,
		children,
		size = 'default',
		...restProps
	}: WithoutChild<SelectPrimitive.TriggerProps> & {
		size?: 'sm' | 'default';
	} = $props();
</script>

<SelectPrimitive.Trigger
	bind:ref
	data-slot="select-trigger"
	data-size={size}
	class={cn(selectTriggerClass, className)}
	{...restProps}
>
	<span class="min-w-0 flex-1 truncate">{@render children?.()}</span>
	<ChevronDownIcon class={selectChevronClass} />
</SelectPrimitive.Trigger>
