<script lang="ts">
	import type { Latest, Server, ServerAlertKind } from '#lib/api/types/servers.js';
	import ArrowRight from '@lucide/svelte/icons/arrow-right';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ChartPanel from './ChartPanel.svelte';
	import ContainersTable from './ContainersTable.svelte';
	import DiskList from './DiskList.svelte';
	import ServerBackups from './ServerBackups.svelte';
	import ServerCharts from './ServerCharts.svelte';
	import ServerInfo from './ServerInfo.svelte';
	import { limit, type Effective } from './metrics.js';
	import type { View } from './range.js';

	type Props = {
		slug: string;
		server: Server;
		latest: Latest | undefined;
		view: View;
		eff: Record<ServerAlertKind, Effective> | null;
		onallcontainers: () => void;
	};
	let { slug, server, latest, view, eff, onallcontainers }: Props = $props();

	// The card stays about as tall as a chart: a few containers, stopped ones first so a problem
	// is never hidden; the full list is the Containers tab.
	const PREVIEW = 4;

	const cores = $derived(server.host_info?.cores ?? 0);
	const loadLim = $derived(limit(eff, 'load'));
	const limits = $derived({
		cpu: limit(eff, 'cpu'),
		load: loadLim != null && cores ? loadLim * cores : null,
		swap: limit(eff, 'swap'),
		cpuTemp: limit(eff, 'cpu_temp'),
		diskTemp: limit(eff, 'disk_temp')
	});
	const containers = $derived(latest?.containers ?? []);
	const running = $derived(containers.filter((c) => c.state === 'running').length);
	const preview = $derived(
		[...containers]
			.sort((a, b) => Number(a.state === 'running') - Number(b.state === 'running'))
			.slice(0, PREVIEW)
	);
</script>

<div class="grid grid-cols-[minmax(0,2fr)_minmax(0,1fr)] items-start gap-4">
	{#key view}
		<ServerCharts
			{slug}
			id={server.id}
			{view}
			sample={latest?.sample ?? null}
			temps={latest?.temps ?? []}
			fans={latest?.fans ?? []}
			{limits}
		/>
	{/key}
	<div class="space-y-4">
		{#if server.docker_enabled}
			<ChartPanel
				title={t('servers.tab.containers')}
				value={latest
					? t('servers.containers.running', { n: running, total: latest.containers.length })
					: ''}
			>
				<ContainersTable docker={latest?.docker ?? null} containers={preview} compact />
				{#if containers.length > PREVIEW}
					<div class="mt-2 flex justify-end">
						<Button variant="ghost" class="-mr-2 text-text-secondary" onclick={onallcontainers}>
							{t('servers.containers.show_all', { n: containers.length })}<ArrowRight />
						</Button>
					</div>
				{/if}
			</ChartPanel>
		{/if}
		<ChartPanel title={t('servers.tab.disks')}>
			<DiskList
				{slug}
				id={server.id}
				disks={latest?.disks ?? []}
				partial={latest?.disks_partial ?? false}
				limit={limit(eff, 'disk')}
				{view}
			/>
		</ChartPanel>
		<ServerBackups {slug} id={server.id} />
		<ServerInfo {server} />
	</div>
</div>
