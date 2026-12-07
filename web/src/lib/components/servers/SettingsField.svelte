<script lang="ts">
	// A labelled form field on the ui Label: label, the control, then the error or a hint. The
	// control gets the id through the snippet argument.
	import type { Snippet } from 'svelte';
	import { Label } from '#lib/components/ui/label/index.js';

	type Props = {
		label: string;
		optional?: string;
		hint?: string;
		error?: string;
		children: Snippet<[string]>;
	};
	let { label, optional, hint = '', error, children }: Props = $props();
	const id = $props.id();
</script>

<div class="flex flex-col gap-1.5">
	<Label for={id}>
		{label}
		{#if optional}<span class="font-normal text-text-tertiary">{optional}</span>{/if}
	</Label>
	{@render children(id)}
	{#if error}
		<span class="text-xs text-danger">{error}</span>
	{:else if hint}
		<span class="text-xs text-text-tertiary">{hint}</span>
	{/if}
</div>
