<script lang="ts">
	// Overview tile of Sites and SSL (docs/spec/stage-2-sites.md, UI "Dashboard tiles"): the worst
	// sites with their 24 h uptime and latency sparkline, "+N more", and one SSL line linking to /ssl.
	import Globe from '@lucide/svelte/icons/globe';
	import { ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { SitesTile, SSLTile } from '#lib/api/types/overview.js';
	import type { Sparklines } from '#lib/api/types/sites.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { formatUptime } from '#lib/utils/format.js';
	import Sparkline from '#lib/components/common/Sparkline.svelte';
	import { sparklines } from '#lib/components/sites/api.js';
	import { sharedMax } from '#lib/components/sites/chart.js';
	import ModuleCard from './ModuleCard.svelte';
	import { sitesExtra, sitesHeadline, sslParts } from './sites.js';
	import { sitesState } from './summary.js';
	import TileRow from './TileRow.svelte';
	import { tones as toneCls, type Tone } from '#lib/components/common/styles.js';

	type Props = { sites: SitesTile; ssl: SSLTile | null | undefined; slug: string };
	let { sites: s, ssl, slug }: Props = $props();

	const ROWS = 5;
	const tones: Record<string, Tone> = {
		up: 'success',
		down: 'danger',
		degraded: 'warning',
		paused: 'neutral',
		unknown: 'neutral'
	};
	const rows = $derived(s.rows.slice(0, ROWS));
	const more = $derived(s.total - rows.length);
	const head = $derived(sitesHeadline(s));
	const sub = $derived(
		sitesExtra(s)
			.map((x) => t(`overview.sites.${x.key}`, { n: x.n }))
			.join(' · ') || undefined
	);
	const certs = $derived(ssl?.total ? sslParts(ssl) : []);

	// Sparklines of the shown up rows only, read synchronously so new rows restart the poll.
	const idKey = $derived(
		rows
			.filter((r) => r.status === 'up')
			.map((r) => r.id)
			.join(',')
	);
	const spark = poll(
		(signal) =>
			idKey ? sparklines(slug, idKey.split(','), 24, signal) : Promise.resolve<Sparklines>({}),
		60_000
	);
	$effect(() => spark.start());
	const max = $derived(sharedMax(spark.data));
</script>

<ModuleCard
	icon={Globe}
	title={t('nav.sites')}
	href={ws(slug, '/sites')}
	state={sitesState(s, ssl)}
	headline={t(`overview.sites.${head.key}`, head.params)}
	{sub}
>
	{#each rows as r (r.id)}
		<TileRow tone={tones[r.status] ?? 'neutral'} name={r.name} href={ws(slug, `/sites/${r.id}`)}>
			{#if r.status === 'up' && r.uptime_24h != null}
				<!-- Fixed-width uptime keeps the sparklines aligned. -->
				<span class="inline-flex items-center gap-2" title={t('overview.site.uptime_hint')}>
					<span class="min-w-[8ch] text-right">{formatUptime(r.uptime_24h)}</span>
					<Sparkline
						values={spark.data?.[r.id]?.ms ?? []}
						{max}
						fill={false}
						width={56}
						height={16}
						color="var(--color-brand-blue)"
					/>
				</span>
			{:else}
				<span class={toneCls[tones[r.status] ?? 'neutral'].text}>
					{t(`overview.site.${r.status}`)}
				</span>
			{/if}
		</TileRow>
	{/each}
	{#if more > 0}
		<li class="text-[0.8125rem] leading-5">
			<a href={ws(slug, '/sites')} class="text-text-tertiary hover:underline">
				{t('overview.sites.more', { n: more })}
			</a>
		</li>
	{/if}
	{#if certs.length}
		<TileRow tone={certs[0].tone} name={t('overview.ssl.title')} href={ws(slug, '/ssl')}>
			{#each certs as c, i (c.key)}{i ? ' · ' : ''}<span
					class={c.tone === 'danger' || c.tone === 'warning' ? toneCls[c.tone].text : ''}
				>
					{t(`overview.ssl.${c.key}`, { n: c.n })}
				</span>{/each}
		</TileRow>
	{/if}
</ModuleCard>
