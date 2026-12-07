<script lang="ts">
	// DESIGN.md "Form controls": label 6 px above the control; the error (danger) or help text
	// (tertiary) 6 px below. Give the control `id` and `aria-describedby="{id}-error"` on error.
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';

	type Props = {
		label: string;
		id?: string;
		help?: string;
		error?: string;
		optional?: boolean;
		class?: string;
		children: Snippet;
	};
	let { label, id, help, error, optional = false, class: cls, children }: Props = $props();
</script>

<div class={cn('flex min-w-0 flex-col gap-1.5', cls)}>
	<label for={id} class="text-[13px] leading-[18px] font-medium text-text-secondary">
		{label}{#if optional}<span class="font-normal text-text-tertiary">
				{t('common.optional')}
			</span>{/if}
	</label>
	{@render children()}
	{#if error}
		<p id={id ? `${id}-error` : undefined} class="text-xs text-danger">{error}</p>
	{:else if help}
		<p class="text-xs text-text-tertiary">{help}</p>
	{/if}
</div>
