<script lang="ts">
	// DESIGN.md "Status badge": 20px, tint fill, edge border, a word next to the color.
	import type { Snippet } from 'svelte';
	import { cn } from '#lib/utils.js';
	import { toneBadge, toneBg, type Tone } from './tone.js';

	type Props = { tone: Tone; dot?: boolean; class?: string; children: Snippet };
	let { tone, dot = false, class: klass, children }: Props = $props();
</script>

<span
	class={cn(
		'inline-flex h-5 shrink-0 items-center gap-1.5 rounded-sm border px-1.5 text-xs leading-4 font-medium whitespace-nowrap',
		toneBadge[tone],
		klass
	)}
>
	{#if dot}<span class={cn('size-1.5 rounded-full', toneBg[tone])}></span>{/if}
	{@render children()}
</span>
