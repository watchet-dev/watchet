<script lang="ts">
	// Several of a list, with a search once the list is long.
	import CheckboxField from '#lib/components/common/CheckboxField.svelte';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { Named } from './options.svelte.js';

	type Props = { items: Named[]; picked: string[]; label: string; empty: string };
	let { items, picked = $bindable(), label, empty }: Props = $props();
	let query = $state('');
	const shown = $derived(
		items.filter((x) => x.name.toLowerCase().includes(query.trim().toLowerCase()))
	);
	const toggle = (id: string, on: boolean) =>
		(picked = on ? [...picked, id] : picked.filter((x) => x !== id));
</script>

{#if items.length > 8}
	<!-- Enter in a search must not send the form around it. -->
	<Input
		type="search"
		aria-label="{t('reports.search')}: {label}"
		placeholder={t('reports.search')}
		bind:value={query}
		onkeydown={(e: KeyboardEvent) => e.key === 'Enter' && e.preventDefault()}
	/>
{/if}
<div
	class="flex max-h-56 flex-col gap-2 overflow-y-auto rounded-md border border-border px-3 py-2.5"
	role="group"
	aria-label={label}
>
	{#each shown as x (x.id)}
		<CheckboxField
			label={x.name}
			bind:checked={() => picked.includes(x.id), (on) => toggle(x.id, on)}
		/>
	{:else}
		<p class="text-sm text-text-tertiary">{items.length ? t('reports.no_match') : empty}</p>
	{/each}
</div>
