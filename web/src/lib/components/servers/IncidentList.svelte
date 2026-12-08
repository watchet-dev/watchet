<script lang="ts">
	import Pager from '#lib/components/common/Pager.svelte';
	import { formatStamp } from '#lib/utils/time.js';
	// Incidents of this server: route 55 with source_type=server&source_id=<id> (stage-3 03-api).
	import { api, ws, type Page } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Incident } from '#lib/api/types/servers.js';
	import AckButton from '#lib/components/common/AckButton.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { ago, duration } from './format.js';

	type Props = { slug: string; id: string; canWrite: boolean };
	let { slug, id, canWrite }: Props = $props();

	const res = poll(
		(signal) =>
			api.get<Page<Incident>>(ws(slug, '/incidents'), {
				query: { source_type: 'server', source_id: id, limit: 200 },
				signal
			}),
		30_000
	);
	$effect(() => res.start());
	const kindLabel = (k: string) => t(`servers.kind.${k}`);
</script>

{#if res.error && !res.data}
	<ErrorState error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<Skeleton class="h-40 rounded-xl" />
{:else if res.data.items.length === 0}
	<Card.Root><EmptyState title={t('servers.incidents.none')} /></Card.Root>
{:else}
	<Card.Root class="gap-0 py-0">
		<Pager items={res.data.items}>
			{#snippet children(pageItems: NonNullable<typeof res.data>['items'])}
				<ul class="divide-y divide-border-subtle">
					{#each pageItems as i (i.id)}
						{@const open = i.state === 'open'}
						{@const tone = open ? (i.severity === 'critical' ? 'danger' : 'warning') : 'ok'}
						<li class="flex items-start gap-3 px-5 py-3">
							<span class="mt-2"><StatusDot {tone} pulse={open} /></span>
							<div class="min-w-0 flex-1">
								<div class="flex items-center gap-2">
									<span class="text-[13px] font-semibold">{kindLabel(i.kind)}</span>
									{#if i.detail_id}<span class="font-mono text-xs text-text-tertiary">
											{i.detail_id}
										</span>{/if}
									{#if open}<StatusBadge tone={i.severity === 'critical' ? 'danger' : 'warning'}>
											{t('servers.incidents.open')}
										</StatusBadge>{/if}
								</div>
								{#if i.last_reason}<div class="text-[13px] text-text-secondary">
										{i.last_reason}
									</div>{/if}
							</div>
							<div class="text-right text-xs text-text-tertiary tabular-nums">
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
								{#if i.acked}<div>{t('servers.incidents.acked')}</div>
								{:else if canWrite}<div class="mt-1">
										<AckButton {slug} id={i.id} onacked={res.refresh} />
									</div>{/if}
							</div>
						</li>
					{/each}
				</ul>
			{/snippet}
		</Pager>
	</Card.Root>
{/if}
