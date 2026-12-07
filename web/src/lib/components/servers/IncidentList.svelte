<script lang="ts">
	// Incidents of this server: route 55 with source_type=server&source_id=<id> (stage-3 03-api).
	import { api, ws, type Page } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Incident } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from './Badge.svelte';
	import ErrorCallout from './ErrorCallout.svelte';
	import StatusDot from './StatusDot.svelte';
	import { ago, duration, stamp } from './format.js';
	import { card } from './ui.js';

	type Props = { slug: string; id: string };
	let { slug, id }: Props = $props();

	const res = poll(
		(signal) =>
			api.get<Page<Incident>>(ws(slug, '/incidents'), {
				query: { source_type: 'server', source_id: id, limit: 50 },
				signal
			}),
		30_000
	);
	$effect(() => res.start());
	const kindLabel = (k: string) => t(`servers.kind.${k}`);
</script>

{#if res.error && !res.data}
	<ErrorCallout error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<div class="h-40 animate-pulse rounded-xl bg-fill-hover"></div>
{:else if res.data.items.length === 0}
	<div class="{card} px-5 py-10 text-center text-[13px] text-text-tertiary">
		{t('servers.incidents.none')}
	</div>
{:else}
	<ul class="{card} divide-y divide-border-subtle">
		{#each res.data.items as i (i.id)}
			{@const open = i.state === 'open'}
			<li class="flex items-start gap-3 px-5 py-3">
				<span class="mt-2">
					<StatusDot
						tone={open ? (i.severity === 'critical' ? 'danger' : 'warning') : 'success'}
						pulse={open}
					/>
				</span>
				<div class="min-w-0 flex-1">
					<div class="flex items-center gap-2">
						<span class="text-[13px] font-semibold">{kindLabel(i.kind)}</span>
						{#if i.detail_id}<span class="font-mono text-xs text-text-tertiary">
								{i.detail_id}
							</span>{/if}
						{#if open}<Badge tone={i.severity === 'critical' ? 'danger' : 'warning'}>
								{t('servers.incidents.open')}
							</Badge>{/if}
					</div>
					{#if i.last_reason}<div class="text-[13px] text-text-secondary">{i.last_reason}</div>{/if}
				</div>
				<div class="text-right text-xs text-text-tertiary tabular-nums">
					<div title={stamp(i.started_ms)}>{ago(i.started_ms)}</div>
					<div>
						{open
							? t('servers.incidents.for', { d: duration((Date.now() - i.started_ms) / 1000) })
							: t('servers.incidents.lasted', {
									d: duration(((i.resolved_ms ?? i.started_ms) - i.started_ms) / 1000)
								})}
					</div>
				</div>
			</li>
		{/each}
	</ul>
{/if}
