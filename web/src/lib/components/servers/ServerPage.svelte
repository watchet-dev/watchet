<script lang="ts">
	import { formatStamp } from '#lib/utils/time.js';
	// /w/[slug]/servers/[id] (stage-1 B.8 + stage-3 §7): header, stat tiles, tabs with charts,
	// containers, disks, incidents, thresholds and settings.
	import { all, api, ApiError, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { AlertRule, Latest, Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import InstallCard from './InstallCard.svelte';
	import ServerActions from './ServerActions.svelte';
	import ServerHeader from './ServerHeader.svelte';
	import ServerOverview from './ServerOverview.svelte';
	import ServerStats from './ServerStats.svelte';
	import ServerTabs from './ServerTabs.svelte';
	import ContainersTable from './ContainersTable.svelte';
	import DiskList from './DiskList.svelte';
	import CommandsPanel from './CommandsPanel.svelte';
	import IncidentList from './IncidentList.svelte';
	import ServerSettings from './ServerSettings.svelte';
	import ThresholdsPanel from './ThresholdsPanel.svelte';
	import { clock } from './format.js';
	import {
		attentionReasons,
		effectiveRules,
		limit,
		liveFromLatest,
		type Range,
		type Tab
	} from './metrics.js';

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
	const canWrite = $derived(auth.can(slug, 'servers.manage'));
	const canCommand = $derived(auth.can(slug, 'servers.commands'));
	const canAck = $derived(auth.isDeveloper(slug));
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

	function handleAction(a: 'rotate' | 'delete') {
		action = a;
	}
	function handleSaved(s: Server) {
		server.data = s;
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
			<Alert.Root variant="destructive" role="status">
				<Alert.Title>
					{#if lastSample}
						<span title={formatStamp(lastSample)}>
							{t('servers.no_data_since', { time: clock(lastSample) })}
						</span>
					{:else}{t('servers.status.offline')}{/if}
				</Alert.Title>
				<Alert.Description>
					{t('servers.offline_hint', { s: srv.offline_after_s })}
				</Alert.Description>
			</Alert.Root>
		{/if}
		{#if neverConnected}
			<InstallCard server={srv} {canWrite} onrotate={() => (action = 'rotate')} />
		{/if}
		{#if latest.error && !latest.data}
			<ErrorState error={latest.error} onretry={latest.refresh} />
		{/if}
		{#if latest.data}<ServerStats latest={latest.data} server={srv} {eff} />{/if}

		<ServerTabs bind:tab bind:range server={srv} latest={latest.data} {canWrite} />

		{#if tab === 'overview'}
			<ServerOverview
				{slug}
				server={srv}
				latest={latest.data}
				{range}
				{eff}
				onallcontainers={() => (tab = 'containers')}
			/>
		{:else if tab === 'containers'}
			<Card.Root class="py-2">
				<Card.Content>
					<ContainersTable
						docker={latest.data?.docker ?? null}
						containers={latest.data?.containers ?? []}
					/>
				</Card.Content>
			</Card.Root>
		{:else if tab === 'disks'}
			<Card.Root class="max-w-[45rem]">
				<Card.Content class="pt-5">
					<DiskList {slug} {id} disks={latest.data?.disks ?? []} limit={limit(eff, 'disk')} />
				</Card.Content>
			</Card.Root>
		{:else if tab === 'incidents'}
			<IncidentList {slug} {id} canWrite={canAck} />
		{:else if tab === 'commands'}
			<CommandsPanel
				current={srv.agent_version}
				release={srv.release_version ?? ''}
				{slug}
				{id}
				canWrite={canCommand}
			/>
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
