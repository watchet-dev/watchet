<script lang="ts">
	// docs/design/app.md "Dialogs": level 3 surface on the backdrop, 10 px radius, 24 px padding;
	// widths 400 (confirm), 480 (default), 640 (forms), 720 (wide); ghost close button top right.
	import { Dialog as DialogPrimitive } from 'bits-ui';
	import XIcon from '@lucide/svelte/icons/x';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn, type WithoutChildrenOrChild } from '#lib/utils.js';
	import DialogOverlay from './dialog-overlay.svelte';
	import DialogPortal from './dialog-portal.svelte';
	import type { Snippet } from 'svelte';
	import type { ComponentProps } from 'svelte';

	const widths = { sm: 'w-[400px]', md: 'w-[480px]', lg: 'w-[640px]', xl: 'w-[720px]' };

	let {
		ref = $bindable(null),
		class: className,
		portalProps,
		children,
		size = 'md',
		showCloseButton = true,
		closeDisabled = false,
		...restProps
	}: WithoutChildrenOrChild<DialogPrimitive.ContentProps> & {
		portalProps?: WithoutChildrenOrChild<ComponentProps<typeof DialogPortal>>;
		children: Snippet;
		size?: keyof typeof widths;
		showCloseButton?: boolean;
		closeDisabled?: boolean;
	} = $props();
</script>

<DialogPortal {...portalProps}>
	<DialogOverlay />
	<DialogPrimitive.Content
		bind:ref
		data-slot="dialog-content"
		class={cn(
			'fixed top-1/2 left-1/2 z-50 flex max-h-[85vh] max-w-[calc(100vw-32px)] -translate-x-1/2 -translate-y-1/2 flex-col gap-5 overflow-y-auto rounded-xl border border-border-default bg-surface-raised p-6 text-text-primary shadow-[0_24px_64px_-16px_#000000cc,inset_0_1px_0_#ffffff0a] duration-300 outline-none data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-[0.98] data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-[0.98] motion-reduce:duration-150',
			widths[size],
			className
		)}
		{...restProps}
	>
		{@render children?.()}
		{#if showCloseButton}
			<DialogPrimitive.Close data-slot="dialog-close" disabled={closeDisabled}>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon-sm"
						class="absolute top-4 right-4"
						aria-label={t('common.close')}
						{...props}
					>
						<XIcon />
					</Button>
				{/snippet}
			</DialogPrimitive.Close>
		{/if}
	</DialogPrimitive.Content>
</DialogPortal>
