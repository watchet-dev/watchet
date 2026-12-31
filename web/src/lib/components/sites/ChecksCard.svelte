<script lang="ts">
	import { formatStamp } from '#lib/utils/time.js';
	// Checks of a site (route 98), newest first: the first 50 are read again every 5 s, "Show more"
	// adds older pages below them.
	import { ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Check } from '#lib/api/types/sites.js';
	import { Paged } from '#lib/components/backups/paged.svelte.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { reasonText } from './conditions.js';
	import { ago, latency } from './format.js';

	/** `http` shows the status code column, which the other checks do not have. */
	type Props = { slug: string; id: string; http: boolean };
	let { slug, id, http }: Props = $props();

	const list = new Paged<Check>(() => ws(slug, `/sites/${id}/checks`), 50);
	// The poll only times the refresh (every 5 s while the tab is visible); the list holds the data.
	const ticker = poll(() => list.refresh((c) => c.ts_ms), 5_000);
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
	<Card.Header><Card.Title>{t('sites.checks.title')}</Card.Title></Card.Header>
	{#if list.error && items.length === 0}
		<Card.Content class="pb-5">
			<ErrorState error={list.error} onretry={() => list.refresh((c) => c.ts_ms)} />
		</Card.Content>
	{:else if list.loading && items.length === 0}
		<Card.Content class="pb-5"><Skeleton class="h-40" /></Card.Content>
	{:else if items.length === 0}
		<Card.Content class="pb-5 text-sm text-text-tertiary">{t('sites.checks.empty')}</Card.Content>
	{:else}
		<div class="max-h-[30rem] overflow-y-auto border-t border-border-subtle">
			<Table.Root class="tabular-nums">
				<Table.Header class="sticky top-0 bg-surface">
					<Table.Row>
						<Table.Head class="w-12">
							<span class="sr-only">{t('sites.col.status')}</span>
						</Table.Head>
						<Table.Head>{t('sites.checks.time')}</Table.Head>
						<Table.Head>{t('sites.checks.trigger')}</Table.Head>
						{#if http}<Table.Head class="text-right">{t('sites.checks.code')}</Table.Head>{/if}
						<Table.Head class="text-right">{t('sites.col.response')}</Table.Head>
						<Table.Head class="w-2/5 min-w-56">{t('sites.checks.error')}</Table.Head>
					</Table.Row>
				</Table.Header>
				<Table.Body>
					{#each items as c (c.ts_ms)}
						<Table.Row>
							<Table.Cell><StatusDot tone={c.ok ? 'ok' : 'danger'} /></Table.Cell>
							<Table.Cell title={formatStamp(c.ts_ms)}>{ago(c.ts_ms)}</Table.Cell>
							<Table.Cell class="text-text-tertiary">
								{t(`sites.trigger.${c.trigger}`)}
							</Table.Cell>
							{#if http}
								<Table.Cell class="text-right font-mono">{c.status_code ?? '—'}</Table.Cell>
							{/if}
							<Table.Cell class="text-right">{latency(c.latency_ms)}</Table.Cell>
							<Table.Cell
								class="max-w-0 truncate font-mono text-xs text-danger"
								title={reasonText(c.error ?? '')}
							>
								{reasonText(c.error ?? '')}
							</Table.Cell>
						</Table.Row>
					{/each}
				</Table.Body>
			</Table.Root>
			{#if list.more}
				<div class="border-t border-border-subtle px-5 py-2.5">
					<Button variant="ghost" size="sm" disabled={list.loading} onclick={list.loadMore}>
						{t('sites.checks.more')}
					</Button>
				</div>
			{/if}
		</div>
	{/if}
</Card.Root>
