<script lang="ts">
	import type { Latest, Server } from '#lib/api/types/servers.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import RangePicker from './RangePicker.svelte';
	import type { Tab } from './metrics.js';
	import type { View } from './range.js';

	type Props = {
		tab: Tab;
		view: View;
		server: Server;
		latest: Latest | undefined;
		canWrite: boolean;
	};
	let { tab = $bindable(), view = $bindable(), server, latest, canWrite }: Props = $props();

	const tabs = $derived([
		{ id: 'overview' as const, n: null },
		...(server.docker_enabled
			? [{ id: 'containers' as const, n: latest?.containers.length ?? null }]
			: []),
		{ id: 'disks' as const, n: latest?.disks.length ?? null },
		{ id: 'incidents' as const, n: null },
		{ id: 'commands' as const, n: null },
		...(canWrite
			? [
					{ id: 'thresholds' as const, n: null },
					{ id: 'settings' as const, n: null }
				]
			: [])
	] satisfies { id: Tab; n: number | null }[]);
</script>

<div class="border-b border-border-subtle">
	<!-- The panels render in ServerPage; these tabs only switch `tab`. -->
	<Tabs.Root
		bind:value={
			() => tab,
			(v) => {
				const x = tabs.find((y) => y.id === v);
				if (x) tab = x.id;
			}
		}
	>
		<Tabs.List variant="line">
			{#each tabs as x (x.id)}
				<Tabs.Trigger value={x.id}>
					{t(`servers.tab.${x.id}`)}
					{#if x.n}<span class="text-xs text-text-tertiary tabular-nums">{x.n}</span>{/if}
				</Tabs.Trigger>
			{/each}
		</Tabs.List>
	</Tabs.Root>
</div>
<!-- The window drives the charts and the disk history. -->
{#if tab === 'overview' || tab === 'disks'}<RangePicker bind:view />{/if}
