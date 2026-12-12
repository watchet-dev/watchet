<script lang="ts">
	// A hover and focus tooltip over inline content (DESIGN.md "Tooltip"), on ui/tooltip. The
	// trigger is a plain-looking button, so keyboard users reach it; inside a clickable row it keeps
	// clicks to itself. `content` is plain text or a snippet for richer tips.
	import type { Snippet } from 'svelte';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import { cn } from '#lib/utils.js';

	type Props = {
		content: string | Snippet;
		side?: 'top' | 'right' | 'bottom' | 'left';
		class?: string;
		contentClass?: string;
		/** Called each time the tip opens, e.g. to load what it shows. */
		onopen?: () => void;
		children: Snippet;
	};
	let { content, side = 'top', class: cls, contentClass, onopen, children }: Props = $props();
</script>

<Tooltip.Provider delayDuration={400}>
	<Tooltip.Root
		onOpenChange={(o: boolean) => {
			if (o) onopen?.();
		}}
	>
		<Tooltip.Trigger class={cn('max-w-full cursor-default text-left outline-offset-2', cls)}>
			{@render children()}
		</Tooltip.Trigger>
		<Tooltip.Content {side} class={contentClass}>
			{#if typeof content === 'string'}{content}{:else}{@render content()}{/if}
		</Tooltip.Content>
	</Tooltip.Root>
</Tooltip.Provider>
