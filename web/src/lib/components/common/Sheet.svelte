<script lang="ts">
	// Right-side drawer on ui/sheet with Modal's API: title, description, a scrolling body and a
	// footer pinned to the bottom. `busy` blocks Escape and the backdrop while a request runs.
	import type { Snippet } from 'svelte';
	import * as Sheet from '#lib/components/ui/sheet/index.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		busy?: boolean;
		children: Snippet;
		footer?: Snippet;
	};
	let { open = $bindable(), title, description, busy = false, children, footer }: Props = $props();
</script>

<Sheet.Root bind:open>
	<Sheet.Content
		interactOutsideBehavior={busy ? 'ignore' : 'close'}
		escapeKeydownBehavior={busy ? 'ignore' : 'close'}
	>
		<Sheet.Header>
			<Sheet.Title>{title}</Sheet.Title>
			{#if description}<Sheet.Description>{description}</Sheet.Description>{/if}
		</Sheet.Header>
		<div class="min-h-0 flex-1 overflow-y-auto px-6 pb-6">{@render children()}</div>
		{#if footer}<Sheet.Footer>{@render footer()}</Sheet.Footer>{/if}
	</Sheet.Content>
</Sheet.Root>
