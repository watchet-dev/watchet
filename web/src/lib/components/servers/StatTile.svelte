<script lang="ts">
	import type { Snippet } from 'svelte';
	import { card } from './ui.js';
	type Props = {
		label: string;
		value: string;
		unit?: string;
		tone?: 'default' | 'success' | 'warning' | 'danger';
		sub?: Snippet;
	};
	let { label, value, unit = '', tone = 'default', sub }: Props = $props();
	const color = {
		default: 'text-text-primary',
		success: 'text-success',
		warning: 'text-warning',
		danger: 'text-danger'
	};
</script>

<div class="{card} px-5 py-4">
	<div class="text-xs text-text-tertiary">{label}</div>
	<div class="mt-1 flex items-baseline gap-1">
		<span class="text-[28px] leading-9 font-semibold tabular-nums {color[tone]}">{value}</span>
		{#if unit}<span class="text-sm text-text-tertiary">{unit}</span>{/if}
	</div>
	{#if sub}<div class="mt-1 truncate text-xs text-text-tertiary">{@render sub()}</div>{/if}
</div>
