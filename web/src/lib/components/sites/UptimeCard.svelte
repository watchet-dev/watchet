<script lang="ts">
	// Uptime tiles (24 h, 7 d, 30 d, 90 d) and the 90-day bars (route 99), polled every 60 s.
	import { api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Uptime } from '#lib/api/types/sites.js';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import StatCard from '#lib/components/common/StatCard.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import UptimeBars from './UptimeBars.svelte';
	import { pct } from './format.js';

	type Props = { slug: string; id: string };
	let { slug, id }: Props = $props();
	const res = poll(
		(signal) => api.get<Uptime>(ws(slug, `/sites/${id}/uptime`), { query: { days: 90 }, signal }),
		60_000
	);
	$effect(() => res.start());
	const KEYS = ['h24', 'd7', 'd30', 'd90'] as const;
</script>

{#if res.error && !res.data}
	<ErrorState error={res.error} onretry={res.refresh} />
{:else if !res.data}
	<div class="grid grid-cols-4 gap-4">
		{#each KEYS as k (k)}<Skeleton class="h-[90px] rounded-xl" />{/each}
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
			/>
		{/each}
	</div>
	<Card.Root>
		<Card.Header>
			<Card.Title>{t('sites.uptime.title', { n: u.days.length })}</Card.Title>
		</Card.Header>
		<Card.Content><UptimeBars days={u.days} /></Card.Content>
	</Card.Root>
{/if}
