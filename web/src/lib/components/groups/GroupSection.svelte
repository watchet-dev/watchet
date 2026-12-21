<script lang="ts">
	// One collapsible section of a list: a header with the name, the count and the select box, then
	// the section's table. A collapsed section renders no rows.
	import type { Snippet } from 'svelte';
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import { t } from '#lib/i18n/index.svelte.js';
	import SelectBox from './SelectBox.svelte';
	import type { BoxState } from './selection.js';

	type Props = {
		title: string;
		count: number;
		collapsed: boolean;
		/** null: the member may not select, so no box. */
		box: BoxState | null;
		ontoggle: () => void;
		onselect: (on: boolean) => void;
		children: Snippet;
	};
	let { title, count, collapsed, box, ontoggle, onselect, children }: Props = $props();
</script>

<section class="flex flex-col gap-2">
	<div class="flex items-center gap-2.5 px-1">
		{#if box}
			<SelectBox
				state={box}
				label={t('groups.select.section', { name: title })}
				onchange={onselect}
			/>
		{/if}
		<button
			type="button"
			class="flex min-w-0 cursor-pointer items-center gap-1.5 rounded-sm text-sm font-semibold outline-none focus-visible:outline-2 focus-visible:outline-focus-ring"
			aria-expanded={!collapsed}
			aria-label={t(collapsed ? 'groups.section.expand' : 'groups.section.collapse', {
				name: title
			})}
			onclick={ontoggle}
		>
			<ChevronDown
				class="size-4 text-text-muted transition-transform {collapsed ? '-rotate-90' : ''}"
			/>
			<span class="truncate">{title}</span>
			<span class="font-mono text-xs font-medium text-text-muted">{count}</span>
		</button>
	</div>
	{#if !collapsed}{@render children()}{/if}
</section>
