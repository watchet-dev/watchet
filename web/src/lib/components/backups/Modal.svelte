<script lang="ts">
	// A centered dialog or a right-side sheet (DESIGN.md: level 2 surface, no blur behind).
	import type { Snippet } from 'svelte';
	import { Dialog } from 'bits-ui';
	import X from '@lucide/svelte/icons/x';
	import { t } from '#lib/i18n/index.svelte.js';
	import { btn } from './ui.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		sheet?: boolean;
		wide?: boolean;
		children: Snippet;
		footer?: Snippet;
	};
	let {
		open = $bindable(),
		title,
		description,
		sheet = false,
		wide = false,
		children,
		footer
	}: Props = $props();
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 bg-backdrop" />
		<Dialog.Content
			class={sheet
				? 'fixed inset-y-0 right-0 z-50 flex w-[560px] max-w-full flex-col border-l border-border-default bg-surface-raised'
				: `fixed top-1/2 left-1/2 z-50 flex max-h-[85vh] w-full -translate-x-1/2 -translate-y-1/2 flex-col rounded-xl border border-border-default bg-surface-raised shadow-2xl ${wide ? 'max-w-[720px]' : 'max-w-[440px]'}`}
		>
			<div class="flex items-start gap-3 px-5 pt-5 pb-3">
				<div class="min-w-0 flex-1">
					<Dialog.Title class="text-base font-semibold text-text-primary">{title}</Dialog.Title>
					{#if description}
						<Dialog.Description class="mt-1 text-[13px] text-text-secondary">
							{description}
						</Dialog.Description>
					{/if}
				</div>
				<Dialog.Close class="{btn.ghost} {btn.icon} -mt-1 -mr-1" aria-label={t('backups.close')}>
					<X class="size-4" />
				</Dialog.Close>
			</div>
			<div class="min-h-0 flex-1 overflow-y-auto px-5 pb-5">{@render children()}</div>
			{#if footer}
				<div class="flex justify-end gap-2 border-t border-border-subtle px-5 py-3">
					{@render footer()}
				</div>
			{/if}
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
