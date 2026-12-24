<script lang="ts">
	// Scrolls so that the list with its search field stays within 280 px and the window.
	import { Command as CommandPrimitive } from 'bits-ui';
	import { cn } from '#lib/utils.js';

	let {
		ref = $bindable(null),
		class: className,
		...restProps
	}: CommandPrimitive.ListProps = $props();
</script>

<CommandPrimitive.List
	bind:ref
	data-slot="command-list"
	class={cn(
		'max-h-[min(15rem,calc(var(--bits-popover-content-available-height,100vh)-2.5rem))] scroll-py-1 overflow-x-hidden overflow-y-auto p-1',
		className
	)}
	{...restProps}
/>
