<script lang="ts">
	import Pager from '#lib/components/common/Pager.svelte';
	import { formatStamp } from '#lib/utils/time.js';
	// Incidents of one site (Stage 1 route 55 with source_type=site), polled every 15 s:
	// start, end, duration, reason, ack.
	import { api, ws, type Page } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Incident } from '#lib/api/types/sites.js';
	import AckButton from '#lib/components/common/AckButton.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { duration, shortTime } from './format.js';

	type Props = { slug: string; id: string; canWrite: boolean };
	let { slug, id, canWrite }: Props = $props();

	const res = poll(
		(signal) =>
			api.get<Page<Incident>>(ws(slug, '/incidents'), {
				query: { source_type: 'site', source_id: id, limit: 200 },
				signal
			}),
		15_000
	);
	$effect(() => res.start());
	const items = $derived(res.data?.items ?? []);
</script>

<Card.Root class="pb-0">
	<Card.Header><Card.Title>{t('sites.incidents.title')}</Card.Title></Card.Header>
	{#if res.error && !res.data}
		<Card.Content class="pb-5"><ErrorState error={res.error} onretry={res.refresh} /></Card.Content>
	{:else if !res.data}
		<Card.Content class="pb-5"><Skeleton class="h-24" /></Card.Content>
	{:else if items.length === 0}
		<Card.Content class="pb-5 text-sm text-text-tertiary">
			{t('sites.incidents.empty')}
		</Card.Content>
	{:else}
		<Pager {items}>
			{#snippet children(pageItems: typeof items)}
				<Table.Root class="border-t border-border-subtle tabular-nums">
					<Table.Header>
						<Table.Row>
							<Table.Head>{t('sites.incidents.start')}</Table.Head>
							<Table.Head>{t('sites.incidents.end')}</Table.Head>
							<Table.Head class="text-right">{t('sites.incidents.duration')}</Table.Head>
							<Table.Head>{t('sites.incidents.reason')}</Table.Head>
							<Table.Head class="text-right">{t('sites.incidents.ack')}</Table.Head>
						</Table.Row>
					</Table.Header>
					<Table.Body>
						{#each pageItems as x (x.id)}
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
									title={x.last_reason || x.cause}
								>
									{x.last_reason || x.cause || t(`sites.kind.${x.kind}`)}
								</Table.Cell>
								<Table.Cell class="text-right text-text-tertiary">
									{#if x.acked}{t('sites.incidents.acked')}
									{:else if canWrite}<AckButton {slug} id={x.id} onacked={res.refresh} />
									{:else}—{/if}
								</Table.Cell>
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			{/snippet}
		</Pager>
	{/if}
</Card.Root>
