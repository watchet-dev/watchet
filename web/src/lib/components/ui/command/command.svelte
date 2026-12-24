<script lang="ts">
	// A searched list driven from its input (DESIGN.md "Select listbox", more than 10 options).
	import { Command as CommandPrimitive } from 'bits-ui';
	import { cn } from '#lib/utils.js';

	let {
		ref = $bindable(null),
		value = $bindable(''),
		class: className,
		...restProps
	}: CommandPrimitive.RootProps = $props();
</script>

<CommandPrimitive.Root
	bind:ref
	bind:value
	data-slot="command"
	class={cn('flex min-h-0 flex-col text-text-primary', className)}
	{...restProps}
/>
