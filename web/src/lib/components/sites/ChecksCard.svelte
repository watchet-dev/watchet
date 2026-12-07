<script lang="ts">
	// The last 50 checks of a site (route 98), polled every 5 s.
	import { api, ws, type Page } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Check } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorCallout from './ErrorCallout.svelte';
	import Skeleton from './Skeleton.svelte';
	import StatusDot from './StatusDot.svelte';
	import { ago, dateTime, latency } from './format.js';
	import { card, td, th } from './ui.js';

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

<section class="{card} overflow-hidden">
	<h2 class="px-5 py-4 text-[15px] font-semibold">{t('sites.checks.title')}</h2>
	{#if res.error && !res.data}
		<div class="px-5 pb-5"><ErrorCallout error={res.error} onretry={res.refresh} /></div>
	{:else if !res.data}
		<div class="px-5 pb-5"><Skeleton class="h-40" /></div>
	{:else if items.length === 0}
		<p class="px-5 pb-5 text-sm text-text-tertiary">{t('sites.checks.empty')}</p>
	{:else}
		<div class="max-h-[480px] overflow-y-auto border-t border-border-subtle">
			<table class="w-full border-collapse">
				<thead class="sticky top-0 bg-surface">
					<tr>
						<th class="{th} w-12"><span class="sr-only">{t('sites.col.status')}</span></th>
						<th class={th}>{t('sites.checks.time')}</th>
						<th class={th}>{t('sites.checks.trigger')}</th>
						<th class="{th} text-right">{t('sites.checks.code')}</th>
						<th class="{th} text-right">{t('sites.col.response')}</th>
						<th class={th}>{t('sites.checks.error')}</th>
					</tr>
				</thead>
				<tbody>
					{#each items as c (c.ts_ms)}
						<tr class="group">
							<td class="{td} h-9"><StatusDot tone={c.ok ? 'ok' : 'bad'} /></td>
							<td class="{td} h-9" title={dateTime(c.ts_ms)}>{ago(c.ts_ms)}</td>
							<td class="{td} h-9 text-text-tertiary">{t(`sites.trigger.${c.trigger}`)}</td>
							<td class="{td} h-9 text-right font-mono">{c.status_code ?? '—'}</td>
							<td class="{td} h-9 text-right">{latency(c.latency_ms)}</td>
							<td
								class="{td} h-9 max-w-0 truncate font-mono text-xs text-danger"
								title={c.error ?? ''}
							>
								{c.error ?? ''}
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</section>
