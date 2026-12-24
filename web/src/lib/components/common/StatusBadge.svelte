<script lang="ts">
	// DESIGN.md "Status badge" on ui/badge: 20 px, tint fill, edge border, a 6 px dot and a word
	// (never color alone).
	import type { Snippet } from 'svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { cn } from '#lib/utils.js';
	import { tones, toneVariant, type Tone } from './styles.js';

	type Props = {
		tone: Tone;
		dot?: boolean;
		title?: string;
		/** Makes the badge a link. */
		href?: string;
		children: Snippet;
		class?: string;
	};
	let { tone, dot = true, title, href, children, class: cls }: Props = $props();
</script>

<Badge variant={toneVariant(tone)} {title} {href} class={cn(href && 'hover:underline', cls)}>
	{#if dot}<span class={cn('size-1.5 rounded-full', tones[tone].fill)} aria-hidden="true"
		></span>{/if}
	{@render children()}
</Badge>
