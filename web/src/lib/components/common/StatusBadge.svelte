<script lang="ts">
	// DESIGN.md "Status badge": 20 px, tint fill, edge border, dot + a word (never color alone).
	import type { Snippet } from 'svelte';
	import { cn } from '#lib/utils.js';
	import { tones, type Tone } from './styles.js';

	type Props = { tone: Tone; dot?: boolean; children: Snippet; class?: string };
	let { tone, dot = true, children, class: cls }: Props = $props();
</script>

<span
	class={cn(
		'inline-flex h-5 items-center gap-1.5 rounded-sm border px-1.5 text-xs font-medium whitespace-nowrap',
		tones[tone].tint,
		tones[tone].edge,
		tones[tone].text,
		cls
	)}
>
	{#if dot}<span class={cn('size-1.5 rounded-full', tones[tone].fill)} aria-hidden="true"
		></span>{/if}
	{@render children()}
</span>
