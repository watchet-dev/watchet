<script lang="ts">
	// Disks: bar, used/total, growth per day from the 7-day slope, a sparkline of the
	// selected window.
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import Pager from '#lib/components/common/Pager.svelte';
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { DiskSeries, LatestDisk } from '#lib/api/types/servers.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import Meter from '#lib/components/common/Meter.svelte';
	import Sparkline from '#lib/components/common/Sparkline.svelte';
	import { bytes, pct } from './format.js';
	import { daysToFull, growthPerDay, over, RANGE_MS } from './metrics.js';
	import { bounds, diskRes, type View } from './range.js';

	type Props = {
		slug: string;
		id: string;
		disks: LatestDisk[];
		/** Some mounts are missing from the newest list. */
		partial: boolean;
		limit: number | null;
		view: View;
	};
	let { slug, id, disks, partial, limit, view }: Props = $props();

	const path = $derived(ws(slug, `/servers/${id}/metrics/disks`));
	const hist = poll((signal) => {
		const to = Date.now();
		return api.get<DiskSeries>(path, {
			query: { from: to - RANGE_MS['7d'], to, res: '1h' },
			signal
		});
	}, 300_000);
	$effect(() => hist.start());
	const spark = $derived.by(() => {
		const v = view;
		const p = path;
		return poll((signal) => {
			const query = { ...bounds(v, Date.now()), res: diskRes(v.res) };
			return api.get<DiskSeries>(p, { query, signal });
		}, 60_000);
	});
	$effect(() => spark.start());

	const rows = $derived(
		disks.map((d) => {
			const h = hist.data?.mounts[d.mount];
			const perDay = h && hist.data ? growthPerDay(hist.data.ts_ms, h.used) : null;
			const pcts = spark.data?.mounts[d.mount]?.pct ?? [];
			return { d, perDay, full: daysToFull(d.avail, perDay), spark: pcts };
		})
	);
</script>

{#if partial}
	<p class="mb-4 flex items-start gap-1.5 text-xs text-warning">
		<TriangleAlert class="mt-px size-3.5 shrink-0" />{t('servers.disks.partial')}
	</p>
{/if}
{#if disks.length === 0}
	<p class="py-6 text-center text-[0.8125rem] text-text-tertiary">{t('servers.disks.none')}</p>
{:else}
	<Pager items={rows}>
		{#snippet children(pageItems: typeof rows)}
			<ul class="space-y-5">
				{#each pageItems as { d, perDay, full, spark } (d.mount)}
					{@const warn = over(d.pct, limit)}
					<li>
						<div class="flex items-baseline gap-2 text-[0.8125rem]">
							<span class="truncate font-mono font-medium" title={d.mount}>{d.mount}</span>
							<span class="text-text-tertiary tabular-nums">
								{bytes(d.used)} / {bytes(d.total)}
							</span>
							<span class="ml-auto tabular-nums {warn ? 'text-warning' : ''}">{pct(d.pct)}</span>
						</div>
						<div class="mt-1.5">
							<Meter value={d.pct} warn={warn ? 0 : Infinity} crit={Infinity} />
						</div>
						<div class="mt-1.5 flex items-center justify-between gap-3 text-xs text-text-tertiary">
							<span class={full != null && full < 14 ? 'text-warning' : ''}>
								{#if perDay != null}
									{t('servers.disks.per_day', { v: `${perDay >= 0 ? '+' : ''}${bytes(perDay)}` })}
									{#if full != null}· {tn('servers.disks.full_in', full)}{/if}
								{:else}
									{t('servers.disks.free', { v: bytes(d.avail) })}
								{/if}
								{#if d.inodes_pct != null}· {t('servers.disks.inodes', {
										v: pct(d.inodes_pct)
									})}{/if}
							</span>
							<Sparkline values={spark} max={100} fill={false} width={96} height={20} />
						</div>
					</li>
				{/each}
			</ul>
		{/snippet}
	</Pager>
{/if}
