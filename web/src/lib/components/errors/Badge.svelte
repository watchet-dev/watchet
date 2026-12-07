<script lang="ts">
	// Status badge (DESIGN.md "Status"): tint fill, edge, colored text, always with a word.
	import type { Snippet } from 'svelte';
	import { TONE_BADGE, type Tone } from './format.js';

	type Props = { tone: Tone; dot?: boolean; children: Snippet };
	let { tone, dot = false, children }: Props = $props();
</script>

<span
	class="inline-flex h-5 items-center gap-1.5 rounded-sm border px-1.5 text-xs font-medium {TONE_BADGE[
		tone
	]}"
>
	{#if dot}<span class="size-1.5 rounded-full bg-current"></span>{/if}
	{@render children()}
</span>
