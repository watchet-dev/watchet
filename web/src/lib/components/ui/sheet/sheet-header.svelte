<script lang="ts">
	// The drawer's header: title and description on the left, the close button on the right,
	// centred on the title line (24 px line, 28 px button, -2 px margin).
	import { Dialog as SheetPrimitive } from 'bits-ui';
	import XIcon from '@lucide/svelte/icons/x';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn, type WithElementRef } from '#lib/utils.js';
	import type { HTMLAttributes } from 'svelte/elements';

	let {
		ref = $bindable(null),
		class: className,
		children,
		...restProps
	}: WithElementRef<HTMLAttributes<HTMLDivElement>> = $props();
</script>

<div
	bind:this={ref}
	data-slot="sheet-header"
	class={cn('flex items-start gap-3 px-6 pt-5 pb-4', className)}
	{...restProps}
>
	<div class="flex min-w-0 flex-1 flex-col gap-1">{@render children?.()}</div>
	<SheetPrimitive.Close data-slot="sheet-close">
		{#snippet child({ props })}
			<Button
				variant="ghost"
				size="icon-sm"
				class="-my-0.5 -mr-1.5 shrink-0"
				aria-label={t('common.close')}
				{...props}
			>
				<XIcon />
			</Button>
		{/snippet}
	</SheetPrimitive.Close>
</div>
