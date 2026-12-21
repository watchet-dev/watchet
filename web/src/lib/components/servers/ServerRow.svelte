<script lang="ts" module>
	/**
	 * Columns of the server list: dot, server, CPU, memory, disk, load, CPU sparkline, up, agent. A narrow page
	 * scrolls the list inside its card rather than squeezing the server column.
	 */
	export const rowGrid =
		'min-w-[68rem] grid-cols-[0.5rem_minmax(11rem,1fr)_7rem_7rem_7rem_4.5rem_7.5rem_4.5rem_9rem] gap-x-4';
	/** The same with a leading column for the row's checkbox (S17-UI-3). */
	export const rowGridSelect =
		'min-w-[72rem] grid-cols-[1.5rem_0.5rem_minmax(11rem,1fr)_7rem_7rem_7rem_4.5rem_7.5rem_4.5rem_9rem] gap-x-4';
</script>

<script lang="ts">
	import { formatStamp } from '#lib/utils/time.js';
	import BellOff from '@lucide/svelte/icons/bell-off';
	import type { LiveItem, Server, ServerAlertKind } from '#lib/api/types/servers.js';
	import { isMuted } from '#lib/components/common/mute.js';
	import { ws } from '#lib/api/http.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import Meter from '#lib/components/common/Meter.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import Sparkline from '#lib/components/common/Sparkline.svelte';
	import { ago, clock, duration, num, pct } from './format.js';
	import { attentionReasons, limit, over, type Effective } from './metrics.js';

	type Props = {
		server: Server;
		live: LiveItem | undefined;
		spark: (number | null)[];
		eff: Record<ServerAlertKind, Effective> | null;
		slug: string;
		/** Leaves room for the checkbox that the list draws over the first column. */
		selecting?: boolean;
	};
	let { server, live, spark, eff, slug, selecting = false }: Props = $props();

	const status = $derived(live?.status ?? server.status);
	const reasons = $derived(attentionReasons(live, eff, t));
	const since = $derived(live?.last_sample_ms ?? server.last_sample_ms ?? server.last_seen_ms);
	const tone = $derived(
		status === 'offline'
			? 'danger'
			: status === 'pending'
				? 'neutral'
				: reasons.length
					? 'warning'
					: 'ok'
	);
	const edge = $derived(
		tone === 'danger'
			? 'border-l-danger'
			: tone === 'warning'
				? 'border-l-warning'
				: 'border-l-transparent'
	);
	const meters = $derived(
		live
			? [
					{ v: live.cpu, warn: over(live.cpu, limit(eff, 'cpu')) },
					{ v: live.mem_pct, warn: over(live.mem_pct, limit(eff, 'mem')) },
					{ v: live.disk_max_pct, warn: over(live.disk_max_pct, limit(eff, 'disk')) }
				]
			: []
	);
	const meta = $derived(
		[server.host_info?.hostname, server.host_info?.os].filter(Boolean).join(' · ')
	);
	const offlineSince = $derived(live?.status_since_ms ?? server.status_since_ms);
	const containers = $derived(
		live?.containers ? tn('servers.row.containers', live.containers.running) : ''
	);
</script>

<a
	href={ws(slug, `/servers/${server.id}`)}
	class="grid {selecting
		? rowGridSelect
		: rowGrid} min-h-[4.25rem] items-center border-t border-l-2 border-t-border-subtle px-4 py-2.5 hover:bg-fill-hover {edge}"
>
	{#if selecting}<span></span>{/if}
	<StatusDot {tone} pulse={tone === 'danger'} />
	<div class="min-w-0">
		<div class="truncate text-sm font-semibold">
			{server.name}
			{#if isMuted(server.muted_until_ms)}<BellOff
					class="ml-1 inline size-3.5 text-text-muted"
					aria-label={t('common.mute.muted')}
				/>{/if}
		</div>
		{#if server.tags.length || meta || containers}
			<div
				class="truncate text-xs text-text-tertiary"
				title={[meta, containers].filter(Boolean).join(' · ')}
			>
				{#each server.tags as tag (tag)}<Badge
						variant="outline"
						class="mr-1 px-1.5 py-0 text-[0.6875rem]"
					>
						{tag}
					</Badge>{/each}<span class="font-mono">{meta}</span>{#if meta && containers}
					·
				{/if}{containers}
			</div>
		{/if}
		{#if status === 'offline' && since}
			<div class="text-xs text-danger" title={formatStamp(since)}>
				{t('servers.no_data_since', { time: clock(since) })}
			</div>
		{:else if reasons.length}
			<div class="truncate text-xs text-warning">{reasons.join(', ')}</div>
		{/if}
	</div>
	{#if status === 'online' && live}
		{#each meters as m, i (i)}
			<div class="min-w-0">
				<div class={['mb-1 text-right text-xs tabular-nums', m.warn && 'text-warning']}>
					{pct(m.v)}
				</div>
				<Meter value={m.v} warn={m.warn ? 0 : Infinity} crit={Infinity} />
			</div>
		{/each}
		<span class="text-right text-sm tabular-nums">{num(live.load1, 2)}</span>
		<Sparkline values={spark} max={100} fill={false} />
		<span class="text-right text-sm text-text-tertiary tabular-nums">
			{duration(live.uptime_s, 1)}
		</span>
	{:else}
		<span class="col-span-6 text-[0.8125rem] text-text-tertiary">
			{#if status === 'offline' && offlineSince}
				<span title={formatStamp(offlineSince)}>
					{t('servers.offline_for', { d: duration((Date.now() - offlineSince) / 1000) })}
				</span>
			{:else if status === 'offline'}
				{since ? t('servers.offline_since', { time: ago(since) }) : t('servers.status.offline')}
			{:else if status === 'online'}
				{t('servers.waiting_sample')}
			{:else}
				{t('servers.waiting_agent')}
			{/if}
		</span>
	{/if}
	<span class="flex justify-end text-sm text-text-tertiary tabular-nums">
		{#if server.outdated}
			<span title={server.agent_version}>
				<StatusBadge tone="info" dot={false}>{t('servers.outdated')}</StatusBadge>
			</span>
		{:else if server.update_available}
			<span title={server.agent_version}>
				<StatusBadge tone="info" dot={false}>{t('servers.update.badge')}</StatusBadge>
			</span>
		{:else}
			{server.agent_version || '—'}
		{/if}
	</span>
</a>
