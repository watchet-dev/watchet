<script lang="ts">
	// DESIGN.md "Status badge": 20px, caption, tint fill, edge border; an optional 6px dot.
	import type { Snippet } from 'svelte';
	import type { Tone } from './format.js';
	import { badgeTone, toneColor } from './ui.js';
	import { cn } from '#lib/utils.js';

	type Props = { tone: Tone; dot?: boolean; title?: string; children: Snippet };
	let { tone, dot = false, title, children }: Props = $props();
</script>

<span
	{title}
	class={cn(
		'inline-flex h-5 items-center gap-1.5 rounded-sm border px-2 text-[11px] font-semibold whitespace-nowrap',
		badgeTone[tone]
	)}
>
	{#if dot}<span class="size-1.5 rounded-full" style:background={toneColor[tone]}></span>{/if}
	{@render children()}
</span>
