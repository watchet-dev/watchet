<script lang="ts">
	// Dialog per docs/design/app.md "Dialogs": backdrop, title, description, footer right-aligned.
	import type { Snippet } from 'svelte';
	import { Dialog } from 'bits-ui';
	import X from '@lucide/svelte/icons/x';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		width?: 'sm' | 'md' | 'lg';
		/** Blocks Escape and backdrop close while a request runs. */
		busy?: boolean;
		children: Snippet;
		footer?: Snippet;
	};
	let {
		open = $bindable(),
		title,
		description,
		width = 'md',
		busy = false,
		children,
		footer
	}: Props = $props();

	const widths = { sm: 'w-[400px]', md: 'w-[480px]', lg: 'w-[640px]' };
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 bg-backdrop" />
		<Dialog.Content
			interactOutsideBehavior={busy ? 'ignore' : 'close'}
			escapeKeydownBehavior={busy ? 'ignore' : 'close'}
			class={cn(
				'fixed top-1/2 left-1/2 z-50 max-h-[85vh] max-w-[calc(100vw-32px)] -translate-x-1/2 -translate-y-1/2 overflow-y-auto rounded-xl border border-border-default bg-surface-raised p-6 shadow-2xl',
				widths[width]
			)}
		>
			<div class="mb-4 flex items-start gap-3 pr-6">
				<div class="min-w-0">
					<Dialog.Title class="text-base font-semibold tracking-[-0.01em]">{title}</Dialog.Title>
					{#if description}
						<Dialog.Description class="mt-1 text-[13px] text-text-secondary">
							{description}
						</Dialog.Description>
					{/if}
				</div>
			</div>
			<Dialog.Close
				disabled={busy}
				aria-label={t('settings.close')}
				class="absolute top-4 right-4 flex size-7 cursor-pointer items-center justify-center rounded-md text-text-tertiary hover:bg-fill-hover hover:text-text-primary disabled:opacity-40"
			>
				<X class="size-4" />
			</Dialog.Close>
			{@render children()}
			{#if footer}
				<div class="mt-6 flex justify-end gap-2">{@render footer()}</div>
			{/if}
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
