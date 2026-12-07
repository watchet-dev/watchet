<script lang="ts">
	import type { Snippet } from 'svelte';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import type { Tone } from '#lib/components/common/styles.js';

	type Props = { tone: Tone | null; name: string; href: string; children?: Snippet };
	let { tone, name, href, children }: Props = $props();
</script>

<li class="flex items-center gap-3 text-sm leading-5">
	{#if tone}<StatusDot {tone} />{/if}
	<a {href} class="min-w-0 flex-1 truncate hover:underline">{name}</a>
	{#if children}
		<span class="shrink-0 font-mono text-xs text-text-tertiary tabular-nums">
			{@render children()}
		</span>
	{/if}
</li>
