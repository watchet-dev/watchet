<script lang="ts">
	// Dialog shell (docs/design/app.md "Dialogs"): backdrop, level-3 surface, title, description,
	// a close button top right.
	import type { Snippet } from 'svelte';
	import { Dialog } from 'bits-ui';
	import X from '@lucide/svelte/icons/x';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		width?: 400 | 480 | 640;
		children: Snippet;
	};
	let { open = $bindable(), title, description = '', width = 480, children }: Props = $props();
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 bg-backdrop" />
		<Dialog.Content
			class="fixed top-1/2 left-1/2 z-50 max-h-[90vh] w-[calc(100vw-32px)] -translate-x-1/2 -translate-y-1/2 overflow-y-auto rounded-xl border border-border-default bg-popover p-6 shadow-2xl"
			style="max-width: {width}px"
		>
			<Dialog.Title class="pr-8 text-base font-semibold">{title}</Dialog.Title>
			{#if description}
				<Dialog.Description class="mt-1 text-[13px] text-text-secondary">
					{description}
				</Dialog.Description>
			{/if}
			<Dialog.Close
				class="absolute top-4 right-4 inline-flex size-8 items-center justify-center rounded-sm text-text-secondary hover:bg-fill-hover hover:text-text-primary"
				aria-label={t('servers.close')}
			>
				<X class="size-4" />
			</Dialog.Close>
			<div class="mt-5">{@render children()}</div>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
