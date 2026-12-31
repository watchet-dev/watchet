<script lang="ts">
	// docs/design/app.md "Dialogs" on ui/dialog: title, description, body, right-aligned footer.
	// `busy` blocks Escape, the backdrop and the close button while a request runs. With `dirty` (the
	// form holds unsaved input) every way to close asks first; the snippets get that close for Cancel.
	// `held` (a value shown only once is on screen) leaves the footer's button as the only way to close.
	import type { Snippet } from 'svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import CloseConfirm from './CloseConfirm.svelte';
	import { CloseGuard } from './closeGuard.svelte.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		/** 400 (confirm), 480 (default), 640 (forms), 720 px. */
		size?: 'sm' | 'md' | 'lg' | 'xl';
		busy?: boolean;
		dirty?: boolean;
		held?: boolean;
		children: Snippet<[close: () => void]>;
		footer?: Snippet<[close: () => void]>;
	};
	let {
		open = $bindable(),
		title,
		description,
		size = 'md',
		busy = false,
		dirty = false,
		held = false,
		children,
		footer
	}: Props = $props();

	const guard = new CloseGuard(
		() => dirty,
		(v) => (open = v)
	);
</script>

<Dialog.Root bind:open={() => open, guard.set}>
	<Dialog.Content
		{size}
		closeDisabled={busy}
		showCloseButton={!held}
		interactOutsideBehavior={busy || held ? 'ignore' : 'close'}
		escapeKeydownBehavior={busy || held ? 'ignore' : 'close'}
	>
		<Dialog.Header>
			<Dialog.Title>{title}</Dialog.Title>
			{#if description}<Dialog.Description>{description}</Dialog.Description>{/if}
		</Dialog.Header>
		<div class="min-w-0">{@render children(guard.request)}</div>
		{#if footer}<Dialog.Footer>{@render footer(guard.request)}</Dialog.Footer>{/if}
	</Dialog.Content>
	<CloseConfirm bind:open={guard.asking} onclose={guard.discard} />
</Dialog.Root>
