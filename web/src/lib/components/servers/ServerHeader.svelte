<script lang="ts">
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import BackLink from '#lib/components/common/BackLink.svelte';
	import { formatStamp } from '#lib/utils/time.js';
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import KeyRound from '@lucide/svelte/icons/key-round';
	import Trash from '@lucide/svelte/icons/trash-2';
	import { api, ws } from '#lib/api/http.js';
	import type { Latest, Server } from '#lib/api/types/servers.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import MuteMenu from '#lib/components/common/MuteMenu.svelte';
	import { isMuted } from '#lib/components/common/mute.js';
	import { toast } from '#lib/components/common/toast.js';
	import MaintenanceChip from '#lib/components/maintenance/MaintenanceChip.svelte';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { ago, bytes, duration } from './format.js';
	import UpdateAgent from './UpdateAgent.svelte';

	type Props = {
		slug: string;
		server: Server;
		latest: Latest | undefined;
		reasons: string[];
		canWrite: boolean;
		onaction: (a: 'rotate' | 'delete') => void;
		onsaved: (s: Server) => void;
	};
	let { slug, server, latest, reasons, canWrite, onaction, onsaved }: Props = $props();

	let muting = $state(false);
	async function handleMute(until: number | null) {
		muting = true;
		try {
			const body = { muted_until_ms: until };
			onsaved(await api.patch<Server>(ws(slug, `/servers/${server.id}`), body));
		} catch (e) {
			toast.error(t('common.mute.failed'), errorMessage(e, 'servers'));
		} finally {
			muting = false;
		}
	}

	const status = $derived(latest?.status ?? server.status);
	const tone = $derived(
		status === 'offline'
			? 'danger'
			: status === 'pending'
				? 'neutral'
				: reasons.length
					? 'warning'
					: 'ok'
	);
	const lastSample = $derived(latest?.last_sample_ms ?? server.last_sample_ms);
	const h = $derived(server.host_info);
	const meta = $derived(
		[
			h?.os,
			h?.cores ? t('servers.stat.vcpu', { n: h.cores }) : '',
			h?.mem_total ? bytes(h.mem_total) : '',
			server.agent_version ? t('servers.meta.agent', { v: server.agent_version }) : '',
			latest?.sample ? t('servers.meta.up', { d: duration(latest.sample.uptime_s, 1) }) : ''
		].filter(Boolean)
	);
</script>

<nav class="mb-2 flex items-center gap-1.5 text-[0.8125rem] text-text-tertiary">
	<a href={ws(slug, '/servers')} class="hover:text-text-primary">{t('servers.title')}</a>
	<ChevronRight class="size-3.5" /><span class="text-text-secondary">{server.name}</span>
</nav>
<header class="flex flex-wrap items-start justify-between gap-4">
	<div class="min-w-0">
		<div class="flex items-center gap-2">
			<BackLink href={ws(slug, '/servers')} />
			<h1 class="flex min-w-0 items-center gap-3 text-2xl font-semibold">
				<StatusDot {tone} pulse={tone === 'danger'} />
				<span class="truncate">{server.name}</span>
				{#if tone === 'warning'}
					<StatusBadge tone="warning">{reasons.join(', ')}</StatusBadge>
				{:else}
					<StatusBadge {tone}>{t(`servers.status.${status}`)}</StatusBadge>
				{/if}
				{#if server.outdated}<StatusBadge tone="info" dot={false}>
						{t('servers.outdated')}
					</StatusBadge>{:else if server.update_available}<StatusBadge tone="info" dot={false}>
						{t('servers.update.badge')}
					</StatusBadge>{/if}
				<MaintenanceChip {slug} type="server" id={server.id} />
			</h1>
		</div>
		<p class="mt-1 text-[0.8125rem] text-text-secondary">
			{#if h?.hostname}<span class="font-mono">{h.hostname}</span> ·{/if}
			{meta.join(' · ')}
			{#if lastSample}
				· <span title={formatStamp(lastSample)}>
					{t('servers.meta.last_sample', { t: ago(lastSample) })}
				</span>
			{/if}
			{#if isMuted(server.muted_until_ms)}
				· <span title={formatStamp(server.muted_until_ms)}>{t('common.mute.muted')}</span>
			{/if}
		</p>
		{#if server.tags.length}
			<ul class="mt-2 flex flex-wrap gap-1.5" aria-label={t('servers.field.tags')}>
				{#each server.tags as tag (tag)}<li><Badge variant="outline">{tag}</Badge></li>{/each}
			</ul>
		{/if}
	</div>
	{#if canWrite}
		<div class="ml-auto flex flex-wrap items-center justify-end gap-2">
			{#if server.update_cmd}<UpdateAgent {server} />{/if}
			<MuteMenu mutedUntil={server.muted_until_ms} disabled={muting} onmute={handleMute} />
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button {...props} variant="outline" size="icon" aria-label={t('servers.more')}>
							<Ellipsis />
						</Button>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="min-w-52">
					<DropdownMenu.Item onSelect={() => onaction('rotate')}>
						<KeyRound />{t('servers.rotate.button')}
					</DropdownMenu.Item>
					<DropdownMenu.Separator />
					<DropdownMenu.Item variant="destructive" onSelect={() => onaction('delete')}>
						<Trash />{t('servers.delete.button')}
					</DropdownMenu.Item>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		</div>
	{/if}
</header>
