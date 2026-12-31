<script lang="ts">
	import { formatStamp } from '#lib/utils/time.js';
	// Incidents of one site or heartbeat (Stage 1 route 55 with source_type), newest first: the first 20 are
	// read again every 15 s, "Show more" adds older pages below them. Start, end, duration, reason, ack.
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Incident } from '#lib/api/types/sites.js';
	import { DETAIL_PAGE, Paged } from '#lib/components/backups/paged.svelte.js';
	import AckButton from '#lib/components/common/AckButton.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { incidentsPath } from '#lib/components/incidents/filters.js';
	import { kindLabel } from '#lib/components/notifications/kinds.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { reasonText } from './conditions.js';
	import { duration, shortTime } from './format.js';

	type Props = { slug: string; id: string; canWrite: boolean; source?: 'site' | 'heartbeat' };
	let { slug, id, canWrite, source = 'site' }: Props = $props();

	const list = new Paged<Incident>(
		() => incidentsPath(slug, { state: 'all', source, kind: '', sourceId: id }),
		DETAIL_PAGE
	);
	const label = (kind: string) => (source === 'site' ? t(`sites.kind.${kind}`) : kindLabel(kind));
	const refresh = () => list.refresh((x) => x.id);
	// The poll only times the refresh of page one; the list holds the data.
	const ticker = poll(refresh, 15_000);
	$effect(() => {
		const stop = ticker.start();
		return () => {
			stop();
			list.stop();
		};
	});
	const items = $derived(list.items);
</script>

<Card.Root class="pb-0">
	<Card.Header><Card.Title>{t('sites.incidents.title')}</Card.Title></Card.Header>
	{#if list.error && items.length === 0}
		<Card.Content class="pb-5"><ErrorState error={list.error} onretry={refresh} /></Card.Content>
	{:else if list.loading && items.length === 0}
		<Card.Content class="pb-5"><Skeleton class="h-24" /></Card.Content>
	{:else if items.length === 0}
		<Card.Content class="pb-5 text-sm text-text-tertiary">
			{t('sites.incidents.empty')}
		</Card.Content>
	{:else}
		<Table.Root class="border-t border-border-subtle tabular-nums">
			<Table.Header>
				<Table.Row>
					<Table.Head>{t('sites.incidents.start')}</Table.Head>
					<Table.Head>{t('sites.incidents.end')}</Table.Head>
					<Table.Head class="text-right">{t('sites.incidents.duration')}</Table.Head>
					<Table.Head class="w-2/5 min-w-56">{t('sites.incidents.reason')}</Table.Head>
					<Table.Head class="text-right">{t('sites.incidents.ack')}</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each items as x (x.id)}
					<Table.Row>
						<Table.Cell title={formatStamp(x.started_ms)}>{shortTime(x.started_ms)}</Table.Cell>
						<Table.Cell title={formatStamp(x.resolved_ms)}>
							{#if x.resolved_ms}{shortTime(x.resolved_ms)}
							{:else}<StatusBadge tone={x.severity === 'warning' ? 'warning' : 'danger'}>
									{t('sites.incidents.ongoing')}
								</StatusBadge>{/if}
						</Table.Cell>
						<Table.Cell class="text-right">
							{duration((x.resolved_ms ?? Date.now()) - x.started_ms)}
						</Table.Cell>
						<Table.Cell
							class="max-w-0 truncate text-text-secondary"
							title={reasonText(x.last_reason || x.cause)}
						>
							{reasonText(x.last_reason || x.cause) || label(x.kind)}
						</Table.Cell>
						<Table.Cell class="text-right text-text-tertiary">
							{#if x.acked}{t('sites.incidents.acked')}
							{:else if canWrite}<AckButton {slug} id={x.id} onacked={refresh} />
							{:else}—{/if}
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		{#if list.more}
			<div class="border-t border-border-subtle px-5 py-2.5">
				<Button variant="ghost" size="sm" disabled={list.loading} onclick={list.loadMore}>
					{t('incidents.more')}
				</Button>
			</div>
		{/if}
	{/if}
</Card.Root>
