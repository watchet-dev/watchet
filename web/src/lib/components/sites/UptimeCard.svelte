<script lang="ts">
	// Uptime tiles (24 h, 7 d, 30 d, 90 d) with the mean latency, the response-time table and the 90-day bars
	// (route 99). The hub caches the answer for 5 minutes, so polling more often shows nothing new.
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Uptime } from '#lib/api/types/sites.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatCard from '#lib/components/common/StatCard.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ResponseTimes from './ResponseTimes.svelte';
	import UptimeBars from './UptimeBars.svelte';
	import { latency, pct } from './format.js';

	type Props = { slug: string; id: string };
	let { slug, id }: Props = $props();
	const res = poll(
		(signal) => api.get<Uptime>(ws(slug, `/sites/${id}/uptime`), { query: { days: 90 }, signal }),
		300_000
	);
	$effect(() => res.start());
	const KEYS = ['h24', 'd7', 'd30', 'd90'] as const;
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
		<Card.Header>
			<Card.Title>{t('sites.uptime.title', { n: u.days.length })}</Card.Title>
		</Card.Header>
		<Card.Content><UptimeBars days={u.days} /></Card.Content>
	</Card.Root>
{/if}
