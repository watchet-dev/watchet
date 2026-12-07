<script lang="ts">
	// Label, control, then the error (danger) or the help text (tertiary), per DESIGN.md.
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = {
		id: string;
		label: string;
		help?: string;
		error?: string;
		optional?: boolean;
		children: Snippet;
	};
	let { id, label, help, error, optional = false, children }: Props = $props();
</script>

<div class="flex flex-col gap-1.5">
	<label for={id} class="text-[13px] leading-[18px] font-medium text-text-secondary">
		{label}
		{#if optional}<span class="font-normal text-text-tertiary">{t('settings.optional')}</span>{/if}
	</label>
	{@render children()}
	{#if error}
		<p id="{id}-error" class="text-xs text-danger">{error}</p>
	{:else if help}
		<p class="text-xs text-text-tertiary">{help}</p>
	{/if}
</div>
