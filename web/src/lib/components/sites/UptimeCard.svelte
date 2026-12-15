<script lang="ts">
	// Uptime tiles (24 h, 7 d, 30 d, 90 d) with the mean latency, the response-time table and the daily
	// bars of a picked period, 90 days by default (route 99). The hub caches the answer for 5 minutes,
	// so polling more often shows nothing new.
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Uptime } from '#lib/api/types/sites.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatCard from '#lib/components/common/StatCard.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ResponseTimes from './ResponseTimes.svelte';
	import UptimeBars from './UptimeBars.svelte';
	import { latency, pct } from './format.js';
	import { BAR_RANGES, barDays, type BarRange } from './periods.js';

	type Props = { slug: string; id: string };
	let { slug, id }: Props = $props();
	let range = $state<BarRange>('90d');
	const res = poll(
		(signal) =>
			api.get<Uptime>(ws(slug, `/sites/${id}/uptime`), {
				query: { days: barDays[range] },
				signal
			}),
		300_000
	);
	$effect(() => res.start());
	const KEYS = ['h24', 'd7', 'd30', 'd90'] as const;
	// Until the new period loads, the bars of the old one stay hidden; the tiles do not depend on it.
	const days = $derived(res.data?.days.length === barDays[range] ? res.data.days : null);
</script>

{#if res.error && !res.data}
	<ErrorState error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<div class="grid grid-cols-4 gap-4">
		{#each KEYS as k (k)}<Skeleton class="h-[5.625rem] rounded-xl" />{/each}
	</div>
	<Skeleton class="h-24 rounded-xl" />
{:else}
	{@const u = res.data}
	<div class="grid grid-cols-4 gap-4">
		{#each KEYS as k (k)}
			<StatCard
				label={t(`sites.uptime.${k}`)}
				value={pct(u.uptime_pct[k])}
				unit={u.uptime_pct[k] != null ? '%' : undefined}
				note={u.latency[k]
					? t('sites.uptime.avg', { ms: latency(u.latency[k].avg_ms) })
					: t('sites.uptime.no_checks')}
			/>
		{/each}
	</div>
	<ResponseTimes windows={u.latency} />
	<Card.Root>
		<Card.Header class="flex items-center gap-3">
			<Card.Title>{t('sites.uptime.title', { n: barDays[range] })}</Card.Title>
			<ToggleGroup.Root
				type="single"
				variant="outline"
				size="sm"
				class="ml-auto"
				bind:value={
					() => range,
					(v) => {
						const r = BAR_RANGES.find((x) => x === v);
						if (r) range = r;
					}
				}
			>
				{#each BAR_RANGES as r (r)}
					<ToggleGroup.Item value={r}>{t(`sites.range.${r}`)}</ToggleGroup.Item>
				{/each}
			</ToggleGroup.Root>
		</Card.Header>
		<Card.Content>
			{#if days}<UptimeBars {days} />{:else}<Skeleton class="h-12" />{/if}
		</Card.Content>
	</Card.Root>
{/if}
