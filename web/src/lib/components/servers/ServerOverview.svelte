<script lang="ts">
	import type { Latest, Server, ServerAlertKind } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ChartPanel from './ChartPanel.svelte';
	import ContainersTable from './ContainersTable.svelte';
	import DiskList from './DiskList.svelte';
	import ServerCharts from './ServerCharts.svelte';
	import { limit, type Effective, type Range } from './metrics.js';

	type Props = {
		slug: string;
		server: Server;
		latest: Latest | undefined;
		range: Range;
		eff: Record<ServerAlertKind, Effective> | null;
	};
	let { slug, server, latest, range, eff }: Props = $props();

	const cores = $derived(server.host_info?.cores ?? 0);
	const loadLim = $derived(limit(eff, 'load'));
	const limits = $derived({
		cpu: limit(eff, 'cpu'),
		load: loadLim != null && cores ? loadLim * cores : null
	});
	const running = $derived(latest?.containers.filter((c) => c.state === 'running').length ?? 0);
</script>

<div class="grid grid-cols-[minmax(0,2fr)_minmax(0,1fr)] items-start gap-4">
	{#key range}
		<ServerCharts {slug} id={server.id} {range} sample={latest?.sample ?? null} {limits} />
	{/key}
	<div class="space-y-4">
		{#if server.docker_enabled}
			<ChartPanel
				title={t('servers.tab.containers')}
				value={latest
					? t('servers.containers.running', { n: running, total: latest.containers.length })
					: ''}
			>
				<ContainersTable
					docker={latest?.docker ?? null}
					containers={latest?.containers ?? []}
					compact
				/>
			</ChartPanel>
		{/if}
		<ChartPanel title={t('servers.tab.disks')}>
			<DiskList {slug} id={server.id} disks={latest?.disks ?? []} limit={limit(eff, 'disk')} />
		</ChartPanel>
	</div>
</div>
