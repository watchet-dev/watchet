<script lang="ts">
	// /w/[slug]/servers/[id] (stage-1 B.8 + stage-3 §7): header, stat tiles, tabs with charts,
	// containers, disks, incidents, thresholds and settings.
	import { all, api, ApiError, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { AlertRule, Latest, Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import ErrorCallout from './ErrorCallout.svelte';
	import InstallCard from './InstallCard.svelte';
	import ServerActions from './ServerActions.svelte';
	import ServerHeader from './ServerHeader.svelte';
	import ServerOverview from './ServerOverview.svelte';
	import ServerStats from './ServerStats.svelte';
	import ServerTabs from './ServerTabs.svelte';
	import ContainersTable from './ContainersTable.svelte';
	import DiskList from './DiskList.svelte';
	import IncidentList from './IncidentList.svelte';
	import ServerSettings from './ServerSettings.svelte';
	import ThresholdsPanel from './ThresholdsPanel.svelte';
	import { clock, stamp } from './format.js';
	import {
		attentionReasons,
		effectiveRules,
		limit,
		liveFromLatest,
		type Range,
		type Tab
	} from './metrics.js';
	import { card } from './ui.js';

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

	let tab = $state<Tab>('overview');
	let range = $state<Range>('24h');
	let action = $state<'rotate' | 'delete' | null>(null);
	const canWrite = $derived(auth.role(slug) === 'developer');
	const eff = $derived(rules.data ? effectiveRules(rules.data, id) : null);
	const cores = $derived(server.data?.host_info?.cores ?? null);
	const reasons = $derived(
		latest.data ? attentionReasons(liveFromLatest(latest.data, cores), eff, t) : []
	);
	const lastSample = $derived(latest.data?.last_sample_ms ?? server.data?.last_sample_ms);
	const notFound = $derived(server.error instanceof ApiError && server.error.status === 404);
	const neverConnected = $derived(
		server.data != null && !server.data.connected_ms && !server.data.last_seen_ms
	);

	function handleAction(a: 'thresholds' | 'rotate' | 'delete') {
		if (a === 'thresholds') tab = 'thresholds';
		else action = a;
	}
	function handleSaved(s: Server) {
		server.data = s;
	}
	function handleChanged() {
		void server.refresh();
		void latest.refresh();
	}
</script>

<div class="mx-auto max-w-[1440px] space-y-6">
	{#if !server.data}
		{#if notFound}
			<div class="{card} px-5 py-12 text-center text-[13px] text-text-secondary">
				{t('servers.not_found')}
			</div>
		{:else if server.error}
			<ErrorCallout error={server.error} onretry={server.refresh} />
		{:else}
			<div class="h-16 w-96 animate-pulse rounded-lg bg-fill-hover"></div>
			<div class="h-[102px] animate-pulse rounded-xl bg-fill-hover"></div>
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
			/>
		</div>
		{#if latest.data?.status === 'offline'}
			<div
				role="status"
				class="rounded-lg border border-danger-edge bg-danger-tint px-4 py-2.5 text-[13px]"
			>
				{#if lastSample}
					<span title={stamp(lastSample)}>
						{t('servers.no_data_since', { time: clock(lastSample) })}
					</span>
				{:else}{t('servers.status.offline')}{/if}
				<span class="text-text-secondary">
					· {t('servers.offline_hint', { s: srv.offline_after_s })}
				</span>
			</div>
		{/if}
		{#if neverConnected}
			<InstallCard server={srv} {canWrite} onrotate={() => (action = 'rotate')} />
		{/if}
		{#if latest.error && !latest.data}<ErrorCallout
				error={latest.error}
				onretry={latest.refresh}
			/>{/if}
		{#if latest.data}<ServerStats latest={latest.data} server={srv} {eff} />{/if}

		<ServerTabs bind:tab bind:range server={srv} latest={latest.data} {canWrite} />

		{#if tab === 'overview'}
			<ServerOverview {slug} server={srv} latest={latest.data} {range} {eff} />
		{:else if tab === 'containers'}
			<div class="{card} px-5 py-2">
				<ContainersTable
					docker={latest.data?.docker ?? null}
					containers={latest.data?.containers ?? []}
				/>
			</div>
		{:else if tab === 'disks'}
			<div class="{card} max-w-[720px] px-5 py-5">
				<DiskList {slug} {id} disks={latest.data?.disks ?? []} limit={limit(eff, 'disk')} />
			</div>
		{:else if tab === 'incidents'}
			<IncidentList {slug} {id} />
		{:else if tab === 'thresholds'}
			{#if rules.error && !rules.data}
				<ErrorCallout error={rules.error} onretry={rules.refresh} />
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
