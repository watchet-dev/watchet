<script lang="ts">
	// Segmented control (docs/design/app.md "Segmented control"): canvas track with a border,
	// 6 px radius, 2 px padding, 28 px high by default. `spacing` adds gaps between items.
	import { ToggleGroup as ToggleGroupPrimitive } from 'bits-ui';
	import type { ToggleVariants } from '#lib/components/ui/toggle/index.js';
	import { cn } from '#lib/utils.js';
	import { setToggleGroupCtx } from './context.js';

	let {
		ref = $bindable(null),
		value = $bindable(),
		class: className,
		size = 'default',
		spacing = 0,
		orientation = 'horizontal',
		variant = 'default',
		...restProps
	}: ToggleGroupPrimitive.RootProps &
		ToggleVariants & {
			spacing?: number;
			orientation?: 'horizontal' | 'vertical';
		} = $props();

	setToggleGroupCtx({
		get variant() {
			return variant;
		},
		get size() {
			return size;
		},
		get spacing() {
			return spacing;
		},
		get orientation() {
			return orientation;
		}
	});
</script>

<!--
Discriminated Unions + Destructing (required for bindable) do not
get along, so we shut typescript up by casting `value` to `never`.
-->
<ToggleGroupPrimitive.Root
	bind:value={value as never}
	bind:ref
	{orientation}
	data-slot="toggle-group"
	data-variant={variant}
	data-size={size}
	style={spacing ? `gap: ${spacing * 4}px` : undefined}
	class={cn(
		'inline-flex w-fit items-center gap-0.5 rounded-md border border-border-default bg-canvas p-0.5 data-[orientation=vertical]:flex-col data-[orientation=vertical]:items-stretch',
		className
	)}
	{...restProps}
/>
