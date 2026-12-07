<script lang="ts">
	// Incidents of one site (Stage 1 route 55 with source_type=site), polled every 15 s:
	// start, end, duration, reason, ack.
	import { api, ws, type Page } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Incident } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from './Badge.svelte';
	import ErrorCallout from './ErrorCallout.svelte';
	import Skeleton from './Skeleton.svelte';
	import { dateTime, duration, shortTime } from './format.js';
	import { card, td, th } from './ui.js';

	type Props = { slug: string; id: string };
	let { slug, id }: Props = $props();

	const res = poll(
		(signal) =>
			api.get<Page<Incident>>(ws(slug, '/incidents'), {
				query: { source_type: 'site', source_id: id, limit: 20 },
				signal
			}),
		15_000
	);
	$effect(() => res.start());
	const items = $derived(res.data?.items ?? []);
</script>

<section class="{card} overflow-hidden">
	<h2 class="px-5 py-4 text-[15px] font-semibold">{t('sites.incidents.title')}</h2>
	{#if res.error && !res.data}
		<div class="px-5 pb-5"><ErrorCallout error={res.error} onretry={res.refresh} /></div>
	{:else if !res.data}
		<div class="px-5 pb-5"><Skeleton class="h-24" /></div>
	{:else if items.length === 0}
		<p class="px-5 pb-5 text-sm text-text-tertiary">{t('sites.incidents.empty')}</p>
	{:else}
		<table class="w-full border-collapse border-t border-border-subtle">
			<thead>
				<tr>
					<th class={th}>{t('sites.incidents.start')}</th>
					<th class={th}>{t('sites.incidents.end')}</th>
					<th class="{th} text-right">{t('sites.incidents.duration')}</th>
					<th class={th}>{t('sites.incidents.reason')}</th>
					<th class="{th} text-right">{t('sites.incidents.ack')}</th>
				</tr>
			</thead>
			<tbody>
				{#each items as x (x.id)}
					<tr class="group">
						<td class={td} title={dateTime(x.started_ms)}>{shortTime(x.started_ms)}</td>
						<td class={td} title={dateTime(x.resolved_ms)}>
							{#if x.resolved_ms}{shortTime(x.resolved_ms)}
							{:else}<Badge tone={x.severity === 'warning' ? 'warn' : 'bad'} dot>
									{t('sites.incidents.ongoing')}
								</Badge>{/if}
						</td>
						<td class="{td} text-right">
							{duration((x.resolved_ms ?? Date.now()) - x.started_ms)}
						</td>
						<td class="{td} max-w-0 truncate text-text-secondary" title={x.last_reason || x.cause}>
							{x.last_reason || x.cause || t(`sites.kind.${x.kind}`)}
						</td>
						<td class="{td} text-right text-text-tertiary">
							{x.acked ? t('sites.incidents.acked') : '—'}
						</td>
					</tr>
				{/each}
			</tbody>
		</table>
	{/if}
</section>
