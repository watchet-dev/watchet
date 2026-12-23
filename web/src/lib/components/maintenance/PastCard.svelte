<script lang="ts">
	// Past maintenance, newest first. `rev` changes when a run ended, so page one is read again.
	import { Paged, DETAIL_PAGE } from '#lib/components/backups/paged.svelte.js';
	import type { MaintenanceRun } from '#lib/api/types/maintenance.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatDateTime, formatStamp } from '#lib/utils/time.js';
	import { historyPath } from './api.js';
	import { coversText, lengthText } from './format.js';

	type Props = { slug: string; rev: string };
	let { slug, rev }: Props = $props();

	const list = new Paged<MaintenanceRun>(() => historyPath(slug), DETAIL_PAGE);
	$effect(() => {
		void rev;
		void list.refresh((r) => r.id);
		return list.stop;
	});
	const items = $derived(list.items);
	const minutes = (r: MaintenanceRun) => Math.max(1, Math.round((r.end_ms - r.start_ms) / 60_000));
</script>

<Card.Root class="gap-0 pb-0">
	<Card.Header class="pb-4"><Card.Title>{t('maintenance.past')}</Card.Title></Card.Header>
	{#if list.error && items.length === 0}
		<Card.Content class="pb-5">
			<ErrorState error={list.error} onretry={list.reload} />
		</Card.Content>
	{:else if list.loading && items.length === 0}
		<Card.Content class="pb-5"><Skeleton class="h-24" /></Card.Content>
	{:else if items.length === 0}
		<Card.Content class="pb-5 text-sm text-text-tertiary">
			{t('maintenance.past.empty')}
		</Card.Content>
	{:else}
		<Table.Root class="min-w-[46rem] table-fixed border-t border-border-subtle tabular-nums">
			<Table.Header>
				<Table.Row>
					<Table.Head>{t('maintenance.col.name')}</Table.Head>
					<Table.Head class="w-44">{t('maintenance.col.started')}</Table.Head>
					<Table.Head class="w-44">{t('maintenance.col.ended')}</Table.Head>
					<Table.Head class="w-28">{t('maintenance.col.length')}</Table.Head>
					<Table.Head class="w-48">{t('maintenance.col.covers')}</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each items as r (r.id)}
					{@const covers = coversText(r.all, r.items)}
					<Table.Row>
						<Table.Cell class="truncate" title={r.name}>{r.name}</Table.Cell>
						<Table.Cell title={formatStamp(r.start_ms)}>{formatDateTime(r.start_ms)}</Table.Cell>
						<Table.Cell title={formatStamp(r.end_ms)}>{formatDateTime(r.end_ms)}</Table.Cell>
						<Table.Cell>{lengthText(minutes(r))}</Table.Cell>
						<Table.Cell class="truncate" title={covers}>{covers}</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		{#if list.more}
			<div class="border-t border-border-subtle px-5 py-2.5">
				<Button variant="ghost" size="sm" disabled={list.loading} onclick={list.loadMore}>
					{t('maintenance.past.more')}
				</Button>
			</div>
		{/if}
	{/if}
</Card.Root>
