<script lang="ts">
	// Right-side drawer on ui/sheet with Modal's API: title, description, a scrolling body and a
	// footer pinned to the bottom. `busy` blocks Escape and the backdrop while a request runs; with
	// `dirty` every way to close asks first, and the footer gets that close for Cancel.
	import type { Snippet } from 'svelte';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import CloseConfirm from './CloseConfirm.svelte';
	import { CloseGuard } from './closeGuard.svelte.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		busy?: boolean;
		dirty?: boolean;
		children: Snippet;
		footer?: Snippet<[close: () => void]>;
	};
	let {
		open = $bindable(),
		title,
		description,
		busy = false,
		dirty = false,
		children,
		footer
	}: Props = $props();

	const guard = new CloseGuard(
		() => dirty,
		(v) => (open = v)
	);
</script>

<Sheet.Root bind:open={() => open, guard.set}>
	<Sheet.Content
		interactOutsideBehavior={busy ? 'ignore' : 'close'}
		escapeKeydownBehavior={busy ? 'ignore' : 'close'}
	>
		<Sheet.Header>
			<Sheet.Title>{title}</Sheet.Title>
			{#if description}<Sheet.Description>{description}</Sheet.Description>{/if}
		</Sheet.Header>
		<div class="min-h-0 flex-1 overflow-y-auto px-6 pb-6">{@render children()}</div>
		{#if footer}<Sheet.Footer>{@render footer(guard.request)}</Sheet.Footer>{/if}
	</Sheet.Content>
	<CloseConfirm bind:open={guard.asking} onclose={guard.discard} />
</Sheet.Root>
