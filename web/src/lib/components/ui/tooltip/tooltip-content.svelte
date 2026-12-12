<script lang="ts">
	// DESIGN.md "Tooltip": surface-raised, strong border, 6 px radius, caption, max 280 px, no arrow.
	// No arrow by default; passing `arrowClasses` (stock API) draws one with those classes.
	import { Tooltip as TooltipPrimitive } from 'bits-ui';
	import { cn } from '#lib/utils.js';
	import type { WithoutChildrenOrChild } from '#lib/utils.js';
	import TooltipPortal from './tooltip-portal.svelte';
	import type { ComponentProps } from 'svelte';

	let {
		ref = $bindable(null),
		class: className,
		sideOffset = 4,
		side = 'top',
		children,
		arrowClasses,
		portalProps,
		...restProps
	}: TooltipPrimitive.ContentProps & {
		arrowClasses?: string;
		portalProps?: WithoutChildrenOrChild<ComponentProps<typeof TooltipPortal>>;
	} = $props();
</script>

<TooltipPortal {...portalProps}>
	<TooltipPrimitive.Content
		bind:ref
		data-slot="tooltip-content"
		{sideOffset}
		{side}
		class={cn(
			'z-50 w-fit max-w-[17.5rem] origin-(--bits-tooltip-content-transform-origin) rounded-md border border-border-strong bg-surface-raised px-2 py-1 text-xs text-text-primary duration-200 data-[side=bottom]:slide-in-from-top-1 data-[side=left]:slide-in-from-right-1 data-[side=right]:slide-in-from-left-1 data-[side=top]:slide-in-from-bottom-1 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=delayed-open]:animate-in data-[state=delayed-open]:fade-in-0 data-[state=instant-open]:animate-in data-[state=instant-open]:fade-in-0',
			className
		)}
		{...restProps}
	>
		{@render children?.()}
		{#if arrowClasses}
			<TooltipPrimitive.Arrow>
				{#snippet child({ props })}
					<div {...props}>
						<div
							class={cn(
								'size-2.5 translate-y-[calc(-50%_-_2px)] rotate-45 rounded-[2px] border-r border-b border-border-strong bg-surface-raised',
								arrowClasses
							)}
						></div>
					</div>
				{/snippet}
			</TooltipPrimitive.Arrow>
		{/if}
	</TooltipPrimitive.Content>
</TooltipPortal>
