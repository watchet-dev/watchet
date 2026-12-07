<script lang="ts">
	import ChevronRight from '@lucide/svelte/icons/chevron-right';
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import KeyRound from '@lucide/svelte/icons/key-round';
	import Trash from '@lucide/svelte/icons/trash-2';
	import { DropdownMenu } from 'bits-ui';
	import { ws } from '#lib/api/http.js';
	import type { Latest, Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from './Badge.svelte';
	import StatusDot from './StatusDot.svelte';
	import { ago, bytes, duration, stamp } from './format.js';
	import { btn } from './ui.js';

	type Props = {
		slug: string;
		server: Server;
		latest: Latest | undefined;
		reasons: string[];
		canWrite: boolean;
		onaction: (a: 'thresholds' | 'rotate' | 'delete') => void;
	};
	let { slug, server, latest, reasons, canWrite, onaction }: Props = $props();

	const status = $derived(latest?.status ?? server.status);
	const tone = $derived(
		status === 'offline'
			? 'danger'
			: status === 'pending'
				? 'neutral'
				: reasons.length
					? 'warning'
					: 'success'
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
	const item =
		'flex h-8 cursor-default items-center gap-2 rounded-sm px-2 text-[13px] outline-none data-highlighted:bg-fill-hover';
</script>

<nav class="mb-2 flex items-center gap-1.5 text-[13px] text-text-tertiary">
	<a href={ws(slug, '/servers')} class="hover:text-text-primary">{t('servers.title')}</a>
	<ChevronRight class="size-3.5" /><span class="text-text-secondary">{server.name}</span>
</nav>
<header class="flex items-start justify-between gap-4">
	<div class="min-w-0">
		<h1 class="flex items-center gap-3 text-2xl font-semibold">
			<StatusDot {tone} pulse={tone === 'danger'} />
			<span class="truncate">{server.name}</span>
			{#if tone === 'warning'}
				<Badge tone="warning">{reasons.join(', ')}</Badge>
			{:else}
				<Badge tone={tone === 'danger' ? 'danger' : tone === 'success' ? 'success' : 'neutral'}>
					{t(`servers.status.${status}`)}
				</Badge>
			{/if}
			{#if server.outdated}<Badge tone="info">{t('servers.outdated')}</Badge>{/if}
		</h1>
		<p class="mt-1 text-[13px] text-text-secondary">
			{#if h?.hostname}<span class="font-mono">{h.hostname}</span> ·{/if}
			{meta.join(' · ')}
			{#if lastSample}
				· <span title={stamp(lastSample)}>
					{t('servers.meta.last_sample', { t: ago(lastSample) })}
				</span>
			{/if}
		</p>
	</div>
	{#if canWrite}
		<div class="flex shrink-0 items-center gap-2">
			<button class={btn.secondary} onclick={() => onaction('thresholds')}>
				{t('servers.tab.thresholds')}
			</button>
			<DropdownMenu.Root>
				<DropdownMenu.Trigger class={btn.icon} aria-label={t('servers.more')}>
					<Ellipsis class="size-4" />
				</DropdownMenu.Trigger>
				<DropdownMenu.Portal>
					<DropdownMenu.Content
						align="end"
						sideOffset={4}
						class="z-50 min-w-52 rounded-md border border-border-default bg-popover p-1 shadow-lg"
					>
						<DropdownMenu.Item class={item} onSelect={() => onaction('rotate')}>
							<KeyRound class="size-4 text-text-tertiary" />{t('servers.rotate.button')}
						</DropdownMenu.Item>
						<DropdownMenu.Separator class="my-1 h-px bg-border-subtle" />
						<DropdownMenu.Item class="{item} text-danger" onSelect={() => onaction('delete')}>
							<Trash class="size-4" />{t('servers.delete.button')}
						</DropdownMenu.Item>
					</DropdownMenu.Content>
				</DropdownMenu.Portal>
			</DropdownMenu.Root>
		</div>
	{/if}
</header>
