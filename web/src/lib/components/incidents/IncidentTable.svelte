<script lang="ts">
	// A paged incident list of a workspace, or of the hub with `slug` null: the table, its loading,
	// error and empty states, and "Show more" for older pages.
	import type { Incident } from '#lib/api/types/notifications.js';
	import type { Paged } from '#lib/components/backups/paged.svelte.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import IncidentRow from './IncidentRow.svelte';

	type Props = { slug: string | null; list: Paged<Incident>; canWrite: boolean; empty: string };
	let { slug, list, canWrite, empty }: Props = $props();

	let now = $state(Date.now());
	$effect(() => {
		const timer = setInterval(() => (now = Date.now()), 30_000);
		return () => clearInterval(timer);
	});
</script>

{#if list.error && list.items.length === 0}
	<ErrorState error={list.error} onretry={() => void list.retry()} />
{:else if list.loading && list.items.length === 0}
	<Skeleton class="h-40 rounded-xl" />
{:else if list.items.length === 0}
	<Card.Root><EmptyState title={empty} /></Card.Root>
{:else}
	{#if list.error}
		<ErrorState class="mb-4" error={list.error} onretry={() => void list.retry()} compact />
	{/if}
	<Card.Root class={['py-0', list.stale && 'opacity-60']} aria-busy={list.stale}>
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head class="w-28">{t('incidents.col.state')}</Table.Head>
					<Table.Head class="w-[30%]">{t('incidents.col.source')}</Table.Head>
					<Table.Head>{t('incidents.col.reason')}</Table.Head>
					<Table.Head class="w-44">{t('incidents.col.started')}</Table.Head>
					<Table.Head class="w-28 text-right">{t('incidents.col.duration')}</Table.Head>
					<Table.Head class="w-36 text-right">{t('incidents.col.ack')}</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each list.items as x (x.id)}
					<IncidentRow
						{slug}
						incident={x}
						{canWrite}
						{now}
						onacked={() => void list.refresh((i) => i.id)}
					/>
				{/each}
			</Table.Body>
		</Table.Root>
	</Card.Root>
	{#if list.more}
		<div class="mt-4 flex justify-center">
			<Button variant="outline" loading={list.loading} onclick={list.loadMore}>
				{t('incidents.more')}
			</Button>
		</div>
	{/if}
{/if}
