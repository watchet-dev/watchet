<script lang="ts">
	import { DropdownMenu as DropdownMenuPrimitive } from 'bits-ui';
	import { cn } from '#lib/utils.js';

	let {
		ref = $bindable(null),
		class: className,
		inset,
		variant = 'default',
		...restProps
	}: DropdownMenuPrimitive.ItemProps & {
		inset?: boolean;
		variant?: 'default' | 'destructive';
	} = $props();
</script>

<DropdownMenuPrimitive.Item
	bind:ref
	data-slot="dropdown-menu-item"
	data-inset={inset}
	data-variant={variant}
	class={cn(
		"relative flex h-8 cursor-pointer items-center gap-2 rounded-md px-2 text-[0.8125rem] text-text-secondary outline-none select-none data-disabled:pointer-events-none data-disabled:text-text-disabled data-highlighted:bg-fill-hover data-highlighted:text-text-primary data-inset:pl-8 data-[variant=destructive]:text-danger data-[variant=destructive]:data-highlighted:bg-danger-tint data-[variant=destructive]:data-highlighted:text-danger [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4 [&_svg:not([class*='text-'])]:text-text-tertiary data-highlighted:[&_svg:not([class*='text-'])]:text-text-primary",
		className
	)}
	{...restProps}
/>
