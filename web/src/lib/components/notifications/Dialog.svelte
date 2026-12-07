<script lang="ts">
	// DESIGN/app.md "Dialogs": backdrop, title, description, footer right-aligned, close button.
	import type { Snippet } from 'svelte';
	import { Dialog } from 'bits-ui';
	import X from '@lucide/svelte/icons/x';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		size?: 'sm' | 'md' | 'lg';
		children: Snippet;
		footer?: Snippet;
	};
	let { open = $bindable(), title, description, size = 'md', children, footer }: Props = $props();
	const widths = { sm: 'w-[400px]', md: 'w-[480px]', lg: 'w-[640px]' };
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 bg-backdrop" />
		<Dialog.Content
			class={cn(
				'fixed top-1/2 left-1/2 z-50 max-h-[85vh] -translate-x-1/2 -translate-y-1/2 overflow-y-auto rounded-xl border border-border-default bg-surface-raised p-6 shadow-2xl focus:outline-none',
				widths[size]
			)}
		>
			<Dialog.Title class="pr-8 text-base leading-6 font-semibold tracking-[-0.01em]">
				{title}
			</Dialog.Title>
			{#if description}
				<Dialog.Description class="mt-1 text-[13px] leading-5 text-text-secondary">
					{description}
				</Dialog.Description>
			{/if}
			<Dialog.Close
				class="absolute top-4 right-4 flex size-7 items-center justify-center rounded-sm text-text-secondary hover:bg-fill-hover hover:text-text-primary"
				aria-label={t('notifications.close')}
			>
				<X class="size-4" />
			</Dialog.Close>
			<div class="mt-5">{@render children()}</div>
			{#if footer}
				<div class="mt-6 flex items-center justify-end gap-2">{@render footer()}</div>
			{/if}
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
