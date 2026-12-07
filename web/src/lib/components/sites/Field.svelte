<script lang="ts">
	// DESIGN.md "Form controls": label 6px above, help or error 6px below.
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = {
		label: string;
		id?: string;
		optional?: boolean;
		hint?: string;
		error?: string;
		children: Snippet;
	};
	let { label, id, optional = false, hint, error, children }: Props = $props();
</script>

<div class="flex min-w-0 flex-col gap-1.5">
	<label for={id} class="text-[13px] font-medium text-text-secondary">
		{label}
		{#if optional}<span class="font-normal text-text-tertiary">
				{t('sites.form.optional')}
			</span>{/if}
	</label>
	{@render children()}
	{#if error}
		<span class="text-xs text-danger">{error}</span>
	{:else if hint}
		<span class="text-xs text-text-tertiary">{hint}</span>
	{/if}
</div>
