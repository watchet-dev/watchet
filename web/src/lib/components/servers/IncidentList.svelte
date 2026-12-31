<script lang="ts">
	import { formatStamp } from '#lib/utils/time.js';
	// Incidents of this server: route 55 with source_type=server&source_id=<id> (stage-3 03-api), newest
	// first: the first 20 are read again every 30 s, "Show more" adds older pages below them.
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Incident } from '#lib/api/types/servers.js';
	import { DETAIL_PAGE, Paged } from '#lib/components/backups/paged.svelte.js';
	import AckButton from '#lib/components/common/AckButton.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import { incidentsPath } from '#lib/components/incidents/filters.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { ago, duration } from './format.js';

	type Props = { slug: string; id: string; canWrite: boolean };
	let { slug, id, canWrite }: Props = $props();

	const filters = { state: 'all', source: 'server', kind: '' };
	const list = new Paged<Incident>(
		() => incidentsPath(slug, { ...filters, sourceId: id }),
		DETAIL_PAGE
	);
	const refresh = () => list.refresh((x) => x.id);
	// The poll only times the refresh of page one; the list holds the data.
	const ticker = poll(refresh, 30_000);
	$effect(() => {
		const stop = ticker.start();
		return () => {
			stop();
			list.stop();
		};
	});
	const kindLabel = (k: string) => t(`servers.kind.${k}`);
</script>

{#if list.error && list.items.length === 0}
	<ErrorState error={list.error} onretry={refresh} />
{:else if list.loading && list.items.length === 0}
	<Skeleton class="h-40 rounded-xl" />
{:else if list.items.length === 0}
	<Card.Root><EmptyState title={t('servers.incidents.none')} /></Card.Root>
{:else}
	{#if list.error}
		<ErrorState class="mb-4" error={list.error} onretry={() => void list.retry()} compact />
	{/if}
	<Card.Root class="gap-0 py-0">
		<ul class="divide-y divide-border-subtle">
			{#each list.items as i (i.id)}
				{@const open = i.state === 'open'}
				{@const tone = open ? (i.severity === 'critical' ? 'danger' : 'warning') : 'ok'}
				<li class="flex items-center gap-4 px-5 py-3.5">
					<StatusDot {tone} pulse={open} />
					<div class="min-w-0 flex-1">
						<div class="flex items-center gap-2">
							<span class="text-[0.8125rem] font-semibold">{kindLabel(i.kind)}</span>
							{#if i.detail_id}<span class="font-mono text-xs text-text-tertiary">
									{i.detail_id}
								</span>{/if}
							{#if open}<StatusBadge tone={i.severity === 'critical' ? 'danger' : 'warning'}>
									{t('servers.incidents.open')}
								</StatusBadge>{/if}
						</div>
						{#if i.last_reason}<div
								class="mt-0.5 truncate text-[0.8125rem] text-text-tertiary"
								title={i.last_reason}
							>
								{i.last_reason}
							</div>{/if}
					</div>
					<div class="shrink-0 text-right text-xs leading-5 text-text-tertiary tabular-nums">
						<div title={formatStamp(i.started_ms)}>{ago(i.started_ms)}</div>
						<div>
							{open
								? t('servers.incidents.for', {
										d: duration((Date.now() - i.started_ms) / 1000)
									})
								: t('servers.incidents.lasted', {
										d: duration(((i.resolved_ms ?? i.started_ms) - i.started_ms) / 1000)
									})}
						</div>
					</div>
					<div class="flex w-28 shrink-0 justify-end">
						{#if i.acked}<span class="text-xs text-text-tertiary">
								{t('servers.incidents.acked')}
							</span>
						{:else if canWrite}<AckButton {slug} id={i.id} onacked={refresh} />{/if}
					</div>
				</li>
			{/each}
		</ul>
		{#if list.more}
			<div class="border-t border-border-subtle px-5 py-2.5">
				<Button variant="ghost" size="sm" disabled={list.loading} onclick={list.loadMore}>
					{t('incidents.more')}
				</Button>
			</div>
		{/if}
	</Card.Root>
{/if}
