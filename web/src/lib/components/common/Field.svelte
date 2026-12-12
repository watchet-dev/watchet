<script lang="ts">
	// DESIGN.md "Form controls": label 6 px above the control; the error (danger) or help text
	// (tertiary) 6 px below. The children snippet gets the control's id (given or generated); set
	// `aria-describedby="{id}-error"` on the control when there is an error.
	import type { Snippet } from 'svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';

	type Props = {
		label: string;
		id?: string;
		help?: string;
		error?: string;
		/** true shows the common "optional" word; a string shows that text instead. */
		optional?: boolean | string;
		class?: string;
		children: Snippet<[string]>;
	};
	let { label, id, help, error, optional = false, class: cls, children }: Props = $props();
	const auto = $props.id();
	const fid = $derived(id ?? auto);
</script>

<div class={cn('flex min-w-0 flex-col gap-1.5', cls)}>
	<label for={fid} class="text-[0.8125rem] leading-[1.125rem] font-medium text-text-secondary">
		{label}{#if optional}<span class="font-normal text-text-tertiary">
				{typeof optional === 'string' ? optional : t('common.optional')}
			</span>{/if}
	</label>
	{@render children(fid)}
	{#if error}
		<p id="{fid}-error" class="text-xs text-danger">{error}</p>
	{:else if help}
		<p class="text-xs text-text-tertiary">{help}</p>
	{/if}
</div>
