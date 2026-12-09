<script lang="ts">
	import Pager from '#lib/components/common/Pager.svelte';
	import { formatStamp } from '#lib/utils/time.js';
	// The last 50 checks of a site (route 98), polled every 5 s.
	import { api, ws, type Page } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Check } from '#lib/api/types/sites.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { ago, latency } from './format.js';

	type Props = { slug: string; id: string };
	let { slug, id }: Props = $props();

	const res = poll(
		(signal) =>
			api.get<Page<Check>>(ws(slug, `/sites/${id}/checks`), { query: { limit: 50 }, signal }),
		5_000
	);
	$effect(() => res.start());
	const items = $derived(res.data?.items ?? []);
</script>

<Card.Root class="pb-0">
	<Card.Header><Card.Title>{t('sites.checks.title')}</Card.Title></Card.Header>
	{#if res.error && !res.data}
		<Card.Content class="pb-5"><ErrorState error={res.error} onretry={res.refresh} /></Card.Content>
	{:else if !res.data}
		<Card.Content class="pb-5"><Skeleton class="h-40" /></Card.Content>
	{:else if items.length === 0}
		<Card.Content class="pb-5 text-sm text-text-tertiary">{t('sites.checks.empty')}</Card.Content>
	{:else}
		<Pager {items}>
			{#snippet children(pageItems: typeof items)}
				<div class="max-h-[480px] overflow-y-auto border-t border-border-subtle">
					<Table.Root class="tabular-nums">
						<Table.Header class="sticky top-0 bg-surface">
							<Table.Row>
								<Table.Head class="w-12">
									<span class="sr-only">{t('sites.col.status')}</span>
								</Table.Head>
								<Table.Head>{t('sites.checks.time')}</Table.Head>
								<Table.Head>{t('sites.checks.trigger')}</Table.Head>
								<Table.Head class="text-right">{t('sites.checks.code')}</Table.Head>
								<Table.Head class="text-right">{t('sites.col.response')}</Table.Head>
								<Table.Head>{t('sites.checks.error')}</Table.Head>
							</Table.Row>
						</Table.Header>
						<Table.Body>
							{#each pageItems as c (c.ts_ms)}
								<Table.Row>
									<Table.Cell><StatusDot tone={c.ok ? 'ok' : 'danger'} /></Table.Cell>
									<Table.Cell title={formatStamp(c.ts_ms)}>{ago(c.ts_ms)}</Table.Cell>
									<Table.Cell class="text-text-tertiary">
										{t(`sites.trigger.${c.trigger}`)}
									</Table.Cell>
									<Table.Cell class="text-right font-mono">{c.status_code ?? '—'}</Table.Cell>
									<Table.Cell class="text-right">{latency(c.latency_ms)}</Table.Cell>
									<Table.Cell
										class="max-w-0 truncate font-mono text-xs text-danger"
										title={c.error ?? ''}
									>
										{c.error ?? ''}
									</Table.Cell>
								</Table.Row>
							{/each}
						</Table.Body>
					</Table.Root>
				</div>
			{/snippet}
		</Pager>
	{/if}
</Card.Root>
