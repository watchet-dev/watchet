<script lang="ts">
	// The ping log of a heartbeat (S10-API-1), newest first: page one is read again every 15 s, "Show
	// more" adds older pages below it. Time, kind, run duration, run id, sender and body excerpt.
	import { poll } from '#lib/api/poll.svelte.js';
	import type { HeartbeatPing, PingKind } from '#lib/api/types/heartbeats.js';
	import { DETAIL_PAGE, Paged } from '#lib/components/backups/paged.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import type { Tone } from '#lib/components/common/styles.js';
	import { duration, shortTime } from '#lib/components/sites/format.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatStamp } from '#lib/utils/time.js';
	import { pingsPath } from './api.js';

	type Props = { slug: string; id: string };
	let { slug, id }: Props = $props();

	const tone: Record<PingKind, Tone> = { success: 'ok', start: 'info', fail: 'danger' };
	const list = new Paged<HeartbeatPing>(() => pingsPath(slug, id), DETAIL_PAGE);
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
	<Card.Header><Card.Title>{t('heartbeats.pings.title')}</Card.Title></Card.Header>
	{#if list.error && items.length === 0}
		<Card.Content class="pb-5"><ErrorState error={list.error} onretry={refresh} /></Card.Content>
	{:else if list.loading && items.length === 0}
		<Card.Content class="pb-5"><Skeleton class="h-24" /></Card.Content>
	{:else if items.length === 0}
		<Card.Content class="pb-5 text-sm text-text-tertiary">
			{t('heartbeats.pings.empty')}
		</Card.Content>
	{:else}
		<Table.Root class="table-fixed border-t border-border-subtle tabular-nums">
			<Table.Header>
				<Table.Row>
					<Table.Head class="w-36">{t('heartbeats.pings.time')}</Table.Head>
					<Table.Head class="w-28">{t('heartbeats.pings.kind')}</Table.Head>
					<Table.Head class="w-24 text-right">{t('heartbeats.pings.duration')}</Table.Head>
					<Table.Head class="w-32">{t('heartbeats.pings.rid')}</Table.Head>
					<Table.Head class="w-36">{t('heartbeats.pings.ip')}</Table.Head>
					<Table.Head>{t('heartbeats.pings.body')}</Table.Head>
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each items as p (p.id)}
					<Table.Row>
						<Table.Cell title={formatStamp(p.ts_ms)}>{shortTime(p.ts_ms)}</Table.Cell>
						<Table.Cell>
							<StatusBadge tone={tone[p.kind]}>{t(`heartbeats.kind.${p.kind}`)}</StatusBadge>
						</Table.Cell>
						<Table.Cell class="text-right">
							{p.duration_ms != null ? duration(p.duration_ms) : '—'}
						</Table.Cell>
						<Table.Cell class="truncate font-mono text-xs" title={p.rid}>{p.rid || '—'}</Table.Cell>
						<Table.Cell class="truncate font-mono text-xs" title={p.ip}>{p.ip}</Table.Cell>
						<Table.Cell class="truncate font-mono text-xs text-text-secondary" title={p.body}>
							{p.body || '—'}
						</Table.Cell>
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
		{#if list.more}
			<div class="border-t border-border-subtle px-5 py-2.5">
				<Button variant="ghost" size="sm" disabled={list.loading} onclick={list.loadMore}>
					{t('heartbeats.pings.more')}
				</Button>
			</div>
		{/if}
	{/if}
</Card.Root>
