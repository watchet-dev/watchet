<script lang="ts">
	// Status badge: 20 px, tint fill, edge border, a 6 px dot and a word (never color alone).
	import type { Snippet } from 'svelte';
	import { cn } from '#lib/utils.js';

	type Props = {
		tone?: 'success' | 'danger' | 'warning' | 'info' | 'neutral';
		dot?: boolean;
		children: Snippet;
	};
	let { tone = 'neutral', dot = false, children }: Props = $props();

	const tones = {
		success: 'border-success-edge bg-success-tint text-success',
		danger: 'border-danger-edge bg-danger-tint text-danger',
		warning: 'border-warning-edge bg-warning-tint text-warning',
		info: 'border-info-edge bg-info-tint text-info',
		neutral: 'border-neutral-edge bg-neutral-tint text-text-tertiary'
	};
</script>

<span
	class={cn(
		'inline-flex h-5 items-center gap-1.5 rounded-sm border px-1.5 text-xs font-medium whitespace-nowrap',
		tones[tone]
	)}
>
	{#if dot}<span class="size-1.5 rounded-full bg-current"></span>{/if}
	{@render children()}
</span>
