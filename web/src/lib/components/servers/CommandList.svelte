<script lang="ts">
	// The command list of the commands panel: the state filter, the loaded pages and "Show more".
	import type { Command } from '#lib/api/types/servers.js';
	import type { Paged } from '#lib/components/backups/paged.svelte.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CommandItem from './CommandItem.svelte';

	type Props = { list: Paged<Command>; filter: string; onfilter: (state: string) => void };
	let { list, filter, onfilter }: Props = $props();

	const STATES = ['pending', 'sent', 'acked', 'done', 'failed', 'outcome_unknown'] as const;
</script>

<SelectInput
	class="w-48"
	aria-label={t('servers.commands.filter')}
	value={filter}
	onchange={onfilter}
	options={[
		{ value: '', label: t('servers.commands.all_states') },
		...STATES.map((s) => ({ value: s, label: t(`servers.commands.state.${s}`) }))
	]}
/>
{#if list.error && list.items.length === 0}
	<ErrorState error={list.error} onretry={() => void list.retry()} />
{:else if list.loading && list.items.length === 0}
	<Skeleton class="h-40 rounded-xl" />
{:else if list.items.length === 0}
	<Card.Root>
		<EmptyState title={t(filter ? 'servers.commands.none_state' : 'servers.commands.none')} />
	</Card.Root>
{:else}
	{#if list.error}
		<ErrorState error={list.error} onretry={() => void list.retry()} compact />
	{/if}
	<Card.Root class={['gap-0 py-0', list.stale && 'opacity-60']} aria-busy={list.stale}>
		<ul class="divide-y divide-border-subtle">
			{#each list.items as c (c.id)}<li class="px-5 py-3"><CommandItem command={c} /></li>{/each}
		</ul>
		{#if list.more}
			<div class="border-t border-border-subtle px-5 py-2.5">
				<Button variant="ghost" size="sm" disabled={list.loading} onclick={list.loadMore}>
					{t('servers.commands.more')}
				</Button>
			</div>
		{/if}
	</Card.Root>
{/if}
