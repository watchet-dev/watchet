<script lang="ts">
	// The blocks of a page in their order, and a searched list of the workspace's objects to add.
	import Plus from '@lucide/svelte/icons/plus';
	import type { StatusItem, StatusObject } from '#lib/api/types/status.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Popover from '#lib/components/ui/popover/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import BlockRow from './BlockRow.svelte';
	import { blockOf, itemKey, KINDS, moved } from './form.js';

	type Props = { items: StatusItem[]; objects: StatusObject[]; error?: string };
	let { items = $bindable(), objects, error }: Props = $props();

	let query = $state('');
	const used = $derived(new Set(items.map(itemKey)));
	const free = $derived(
		objects.filter(
			(o) => !used.has(itemKey(o)) && o.name.toLowerCase().includes(query.trim().toLowerCase())
		)
	);
</script>

<div class="flex flex-col gap-1.5">
	<div class="flex items-center justify-between gap-3">
		<h3 class="text-[0.8125rem] font-medium text-text-secondary">{t('status.form.blocks')}</h3>
		<Popover.Root onOpenChange={() => (query = '')}>
			<Popover.Trigger>
				{#snippet child({ props })}
					<Button {...props} type="button" variant="outline" size="sm">
						<Plus />{t('status.form.add_block')}
					</Button>
				{/snippet}
			</Popover.Trigger>
			<Popover.Content align="end" class="flex w-80 max-w-[calc(100vw-2rem)] flex-col gap-2 p-3">
				<Input
					type="search"
					aria-label={t('status.form.search')}
					placeholder={t('status.form.search')}
					bind:value={query}
				/>
				<div class="max-h-72 overflow-y-auto">
					{#each KINDS as kind (kind)}
						{@const rows = free.filter((o) => o.kind === kind)}
						{#if rows.length}
							<p class="px-2 pt-2 pb-1 text-xs text-text-tertiary">{t(`status.kinds.${kind}`)}</p>
							{#each rows as o (o.id)}
								<Button
									type="button"
									variant="ghost"
									size="sm"
									class="w-full justify-start"
									onclick={() => (items = [...items, blockOf(o)])}
								>
									<span class="truncate">{o.name}</span>
								</Button>
							{/each}
						{/if}
					{/each}
					{#if !free.length}
						<p class="px-2 py-2 text-sm text-text-tertiary">
							{objects.length ? t('status.form.no_match') : t('status.form.no_objects')}
						</p>
					{/if}
				</div>
			</Popover.Content>
		</Popover.Root>
	</div>
	{#if items.length}
		<ol class="rounded-md border border-border">
			{#each items as item, i (itemKey(item))}
				<BlockRow
					bind:item={items[i]}
					first={i === 0}
					last={i === items.length - 1}
					onmove={(step: 1 | -1) => (items = moved(items, i, step))}
					onremove={() => (items = items.filter((x) => x !== item))}
				/>
			{/each}
		</ol>
	{:else}
		<p
			class="rounded-md border border-dashed border-border px-3 py-6 text-center text-sm text-text-tertiary"
		>
			{t('status.form.empty')}
		</p>
	{/if}
	{#if error}
		<p class="text-xs text-danger">{error}</p>
	{:else}
		<p class="text-xs text-text-tertiary">{t('status.form.blocks_help')}</p>
	{/if}
</div>
