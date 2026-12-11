<script lang="ts">
	import Globe from '@lucide/svelte/icons/globe';
	import { ws } from '#lib/api/http.js';
	import type { SitesTile, SSLTile } from '#lib/api/types/overview.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { formatUptime } from '#lib/utils/format.js';
	import { latency } from '#lib/components/sites/format.js';
	import ModuleCard from './ModuleCard.svelte';
	import { sitesState } from './summary.js';
	import TileRow from './TileRow.svelte';
	import { tones as toneCls, type Tone } from '#lib/components/common/styles.js';

	type Props = { sites: SitesTile; ssl: SSLTile | null | undefined; slug: string };
	let { sites: s, ssl, slug }: Props = $props();

	const tones: Record<string, Tone> = {
		up: 'success',
		down: 'danger',
		degraded: 'warning',
		paused: 'neutral',
		unknown: 'neutral'
	};
	const headline = $derived(
		s.total === 0
			? t('overview.sites.none')
			: s.down || s.degraded
				? t('overview.sites.mixed', { down: s.down + s.degraded, up: s.up })
				: t('overview.sites.all', { n: s.up })
	);
	const sub = $derived.by(() => {
		if (!ssl?.total) return undefined;
		const bad = ssl.expired + ssl.invalid + ssl.error;
		if (bad) return tn('overview.ssl.bad', bad);
		if (ssl.expiring) return tn('overview.ssl.expiring', ssl.expiring);
		return tn('overview.ssl.ok', ssl.total);
	});
</script>

<ModuleCard
	icon={Globe}
	title={t('nav.sites')}
	href={ws(slug, '/sites')}
	state={sitesState(s, ssl)}
	{headline}
	{sub}
>
	{#each s.rows.slice(0, 5) as r (r.id)}
		<TileRow tone={tones[r.status] ?? 'neutral'} name={r.name} href={ws(slug, `/sites/${r.id}`)}>
			{#if r.status === 'up' && r.uptime_24h != null}
				<!-- Fixed-width columns keep the uptimes aligned whatever the latency's length. -->
				<span class="inline-flex gap-1.5" title={t('overview.site.uptime_hint')}>
					<span class="min-w-[8ch] text-right">{formatUptime(r.uptime_24h)}</span>
					{#if r.avg_ms_24h != null}
						<span aria-hidden="true">·</span>
						<span class="min-w-[9ch] text-right">{latency(r.avg_ms_24h)}</span>
					{/if}
				</span>
			{:else}
				<span class={toneCls[tones[r.status] ?? 'neutral'].text}>
					{t(`overview.site.${r.status}`)}
				</span>
			{/if}
		</TileRow>
	{/each}
</ModuleCard>
