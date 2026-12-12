<script lang="ts">
	// Stat tile (mockup L `stat()`): small label, big tabular value, optional note under it.
	import type { Component, Snippet } from 'svelte';
	import { cn } from '#lib/utils.js';
	import { tones, type Tone } from './styles.js';

	type Props = {
		label: string;
		value: string | number | Snippet;
		unit?: string;
		note?: string | Snippet;
		tone?: Tone;
		icon?: Component;
		children?: Snippet;
	};
	let { label, value, unit, note, tone, icon: Icon, children }: Props = $props();
</script>

<div class="rounded-xl border border-border-subtle bg-surface px-5 py-4">
	<div class="flex items-center gap-1.5 text-xs leading-5.5 text-text-muted">
		{#if Icon}<Icon class="size-3.5" aria-hidden="true" />{/if}{label}
	</div>
	<div
		class={cn(
			'mt-1 text-2xl leading-8 font-semibold tracking-[-0.01em] tabular-nums',
			tone && tones[tone].text
		)}
	>
		{#if typeof value === 'function'}{@render value()}{:else}{value}{/if}{#if unit}<small
				class="ml-0.5 text-sm font-medium text-text-muted"
			>
				{unit}
			</small>{/if}
	</div>
	{#if typeof note === 'function'}<div class="mt-1.5 text-xs leading-5.5 text-text-muted">
			{@render note()}
		</div>
	{:else if note}<div class="mt-1.5 text-xs leading-5.5 text-text-muted">{note}</div>{/if}
	{@render children?.()}
</div>
