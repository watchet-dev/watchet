<script lang="ts">
	// docs/design/app.md "Dialogs" on ui/dialog: title, description, body, right-aligned footer.
	// `busy` blocks Escape, the backdrop and the close button while a request runs.
	import type { Snippet } from 'svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		/** 400 (confirm), 480 (default), 640 (forms), 720 px. */
		size?: 'sm' | 'md' | 'lg' | 'xl';
		busy?: boolean;
		children: Snippet;
		footer?: Snippet;
	};
	let {
		open = $bindable(),
		title,
		description,
		size = 'md',
		busy = false,
		children,
		footer
	}: Props = $props();
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		{size}
		closeDisabled={busy}
		interactOutsideBehavior={busy ? 'ignore' : 'close'}
		escapeKeydownBehavior={busy ? 'ignore' : 'close'}
	>
		<Dialog.Header>
			<Dialog.Title>{title}</Dialog.Title>
			{#if description}<Dialog.Description>{description}</Dialog.Description>{/if}
		</Dialog.Header>
		<div class="min-w-0">{@render children()}</div>
		{#if footer}<Dialog.Footer>{@render footer()}</Dialog.Footer>{/if}
	</Dialog.Content>
</Dialog.Root>
