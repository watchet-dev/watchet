<script lang="ts">
	// Label 6px above the control; help or error 6px below (DESIGN.md "Form controls").
	import type { Snippet } from 'svelte';

	type Props = { id: string; label: string; help?: string; error?: string; children: Snippet };
	let { id, label, help, error, children }: Props = $props();
</script>

<div>
	<label for={id} class="mb-1.5 block text-[13px] leading-[18px] font-medium text-text-secondary">
		{label}
	</label>
	{@render children()}
	{#if error}
		<p id="{id}-error" class="mt-1.5 text-xs text-danger">{error}</p>
	{:else if help}
		<p class="mt-1.5 text-xs text-text-tertiary">{help}</p>
	{/if}
</div>
