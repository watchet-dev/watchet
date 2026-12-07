<script lang="ts">
	import type { Snippet } from 'svelte';
	import { label as labelCls } from './ui.js';
	type Props = { label: string; hint?: string; error?: string; children: Snippet };
	let { label, hint = '', error, children }: Props = $props();
</script>

<label class="block space-y-1.5">
	<span class={labelCls}>{label}</span>
	{@render children()}
	{#if error}
		<span class="block text-xs text-danger">{error}</span>
	{:else if hint}
		<span class="block text-xs text-text-tertiary">{hint}</span>
	{/if}
</label>
