<script lang="ts">
	// /w/[slug]/servers/[id]: header, stat tiles, tabs with charts,
	// containers, disks, incidents, thresholds and settings.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { all, api, ApiError, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { AlertRule, Latest, Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import InstallCard from './InstallCard.svelte';
	import ServerActions from './ServerActions.svelte';
	import ServerHeader from './ServerHeader.svelte';
	import ServerOverview from './ServerOverview.svelte';
	import ServerStats from './ServerStats.svelte';
	import ServerTabs from './ServerTabs.svelte';
	import ServerPanel from './ServerPanel.svelte';
	import ServerSettings from './ServerSettings.svelte';
	import ThresholdsPanel from './ThresholdsPanel.svelte';
	import OfflineBanner from './OfflineBanner.svelte';
	import ClockBanner from './ClockBanner.svelte';
	import SharedTokenBanner from './SharedTokenBanner.svelte';
	import {
		attentionReasons,
		effectiveRules,
		liveFromLatest,
		swapReason,
		tabFrom,
		tabsOf,
		type Tab
	} from './metrics.js';
	import { DEFAULT_VIEW, type View } from './range.js';

	type Props = { slug: string; id: string };
	let { slug, id }: Props = $props();

	const server = poll((signal) => api.get<Server>(ws(slug, `/servers/${id}`), { signal }), 30_000);
	const latest = poll(
		(signal) => api.get<Latest>(ws(slug, `/servers/${id}/latest`), { signal }),
		15_000
	);
	const rules = poll(() => all<AlertRule>(ws(slug, '/alert-rules')));
	$effect(() => server.start());
	$effect(() => latest.start());
	$effect(() => rules.start());

	let view = $state<View>(DEFAULT_VIEW);
	let action = $state<'rotate' | 'delete' | null>(null);
	const canWrite = $derived(auth.can(slug, 'servers.manage'));
	// The tab lives in `?tab=`, so a link such as the update badge opens it.
	const tabs = $derived(
		tabsOf(server.data?.docker_enabled ?? false, {
			thresholds: auth.can(slug, 'alerts.manage'),
			settings: canWrite
		})
	);
	const tab = $derived(tabFrom(page.url.searchParams.get('tab'), tabs));
	const eff = $derived(rules.data ? effectiveRules(rules.data, id) : null);
	const cores = $derived(server.data?.host_info?.cores ?? null);
	const reasons = $derived(
		latest.data
			? [
					...attentionReasons(liveFromLatest(latest.data, cores), eff, t),
					...(latest.data.status === 'online' ? swapReason(latest.data.sample, eff, t) : [])
				]
			: []
	);
	const lastSample = $derived(latest.data?.last_sample_ms ?? server.data?.last_sample_ms);
	const notFound = $derived(server.error instanceof ApiError && server.error.status === 404);
	const neverConnected = $derived(
		server.data != null && !server.data.connected_ms && !server.data.last_seen_ms
	);

	function openTab(next: Tab) {
		const url = new URL(page.url.href);
		if (next === 'overview') url.searchParams.delete('tab');
		else url.searchParams.set('tab', next);
		void goto(url, { replace: true, reset: false });
	}
	function handleAction(a: 'rotate' | 'delete') {
		action = a;
	}
	function handleSaved(s: Server) {
		server.data = s;
		// A poll sent before the save would bring the old values back.
		void server.refresh();
	}
	function handleChanged() {
		void server.refresh();
		void latest.refresh();
	}
</script>

<div class="mx-auto max-w-[90rem] space-y-6">
	{#if !server.data}
		{#if notFound}
			<Card.Root><EmptyState title={t('servers.not_found')} /></Card.Root>
		{:else if server.error}
			<ErrorState error={server.error} onretry={server.refresh} />
		{:else}
			<Skeleton class="h-16 w-96" />
			<Skeleton class="h-[6.375rem] rounded-xl" />
		{/if}
	{:else}
		{@const srv = server.data}
		<div>
			<ServerHeader
				{slug}
				server={srv}
				latest={latest.data}
				{reasons}
				{canWrite}
				onaction={handleAction}
				onsaved={handleSaved}
			/>
		</div>
		{#if latest.data?.status === 'offline'}
			<OfflineBanner
				since={latest.data.status_since_ms}
				lastSample={lastSample ?? null}
				offlineAfter={srv.offline_after_s}
			/>
		{/if}
		{#if srv.token_shared}<SharedTokenBanner />{/if}
		{#if latest.data?.clock_skew_s != null}
			<ClockBanner skew={latest.data.clock_skew_s} />
		{/if}
		{#if neverConnected}
			<InstallCard server={srv} {canWrite} onrotate={() => (action = 'rotate')} />
		{/if}
		{#if latest.error && !latest.data}
			<ErrorState error={latest.error} onretry={latest.refresh} />
		{/if}
		{#if latest.data}<ServerStats latest={latest.data} server={srv} {eff} />{/if}

		<ServerTabs {tab} {tabs} bind:view latest={latest.data} onselect={openTab} />

		{#if tab === 'overview'}
			<ServerOverview
				{slug}
				server={srv}
				latest={latest.data}
				{view}
				{eff}
				onallcontainers={() => openTab('containers')}
			/>
		{:else if tab === 'containers' || tab === 'disks' || tab === 'incidents' || tab === 'commands'}
			<ServerPanel {tab} {slug} server={srv} latest={latest.data} {view} {eff} />
		{:else if tab === 'thresholds'}
			{#if rules.error && !rules.data}
				<ErrorState error={rules.error} onretry={rules.refresh} />
			{:else if rules.data}
				<ThresholdsPanel {slug} server={srv} rules={rules.data} onchange={rules.refresh} />
			{/if}
		{:else if tab === 'settings'}
			<ServerSettings {slug} server={srv} onsaved={handleSaved} />
		{/if}

		{#if canWrite}<ServerActions
				{slug}
				server={srv}
				bind:mode={action}
				onrotated={handleChanged}
			/>{/if}
	{/if}
</div>
