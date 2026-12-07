<script lang="ts">
	import Server from '@lucide/svelte/icons/server';
	import { ws } from '#lib/api/http.js';
	import type { ServersTile } from '#lib/api/types/overview.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import ModuleCard from './ModuleCard.svelte';
	import { loadTone, serverMetrics, serversState } from './summary.js';
	import TileRow from './TileRow.svelte';
	import { tones as toneCls, type Tone } from '#lib/components/common/styles.js';

	type Props = { servers: ServersTile; slug: string };
	let { servers: s, slug }: Props = $props();

	const tones: Record<string, Tone> = { online: 'success', offline: 'neutral', pending: 'info' };
	const headline = $derived(
		s.total === 0
			? t('overview.servers.none')
			: s.offline
				? t('overview.servers.mixed', { off: s.offline, on: s.online })
				: t('overview.servers.all', { n: s.online })
	);
</script>

<ModuleCard
	icon={Server}
	title={t('nav.servers')}
	href={ws(slug, '/servers')}
	state={serversState(s)}
	{headline}
	sub={s.pending ? tn('overview.servers.pending', s.pending) : undefined}
>
	{#each s.cards.slice(0, 5) as c (c.id)}
		{@const worst = Math.max(c.cpu ?? 0, c.mem_pct ?? 0, c.disk_max_pct ?? 0)}
		<TileRow
			tone={c.status === 'online' ? (loadTone(worst) ?? 'success') : (tones[c.status] ?? 'neutral')}
			name={c.name}
			href={ws(slug, `/servers/${c.id}`)}
		>
			{#if c.status !== 'online'}
				{t(`overview.server.${c.status}`)}
			{:else}
				{#each serverMetrics(c) as m, i (m.label)}
					{@const mt = loadTone(m.v)}
					{i ? ' · ' : ''}<span class={mt ? toneCls[mt].text : ''}>
						{m.label}
						{Math.round(m.v)}%
					</span>
				{/each}
			{/if}
		</TileRow>
	{/each}
</ModuleCard>
