<script lang="ts">
	// Dialog shell on bits-ui: backdrop, level 2 surface, title, body, optional footer.
	import { Dialog } from 'bits-ui';
	import X from '@lucide/svelte/icons/x';
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { btn } from './ui.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		wide?: boolean;
		children: Snippet;
		footer?: Snippet;
	};
	let { open = $bindable(), title, description, wide = false, children, footer }: Props = $props();
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 bg-backdrop" />
		<Dialog.Content
			class="fixed top-1/2 left-1/2 z-50 flex max-h-[85vh] w-full -translate-x-1/2 -translate-y-1/2 flex-col rounded-xl border border-border-default bg-surface-raised shadow-xl outline-none {wide
				? 'max-w-2xl'
				: 'max-w-md'}"
		>
			<div class="flex items-start gap-3 px-5 pt-5">
				<div class="min-w-0 flex-1">
					<Dialog.Title class="text-base font-semibold">{title}</Dialog.Title>
					{#if description}
						<Dialog.Description class="mt-1 text-sm text-text-secondary">
							{description}
						</Dialog.Description>
					{/if}
				</div>
				<Dialog.Close class={btn('ghost', 'sm', 'w-7 px-0')} aria-label={t('common.cancel')}>
					<X class="size-4" />
				</Dialog.Close>
			</div>
			<div class="min-h-0 overflow-y-auto px-5 py-4">{@render children()}</div>
			{#if footer}
				<div class="flex justify-end gap-2 border-t border-border-subtle px-5 py-3">
					{@render footer()}
				</div>
			{/if}
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
