<script lang="ts">
	import type { Latest, Server } from '#lib/api/types/servers.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import * as ToggleGroup from '#lib/components/ui/toggle-group/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { RANGES, type Range, type Tab } from './metrics.js';

	type Props = {
		tab: Tab;
		range: Range;
		server: Server;
		latest: Latest | undefined;
		canWrite: boolean;
	};
	let { tab = $bindable(), range = $bindable(), server, latest, canWrite }: Props = $props();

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

<div class="flex items-end justify-between border-b border-border-subtle">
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
	{#if tab === 'overview'}
		<ToggleGroup.Root
			type="single"
			variant="outline"
			size="sm"
			class="mb-2"
			bind:value={
				() => range,
				(v) => {
					const r = RANGES.find((x) => x === v);
					if (r) range = r;
				}
			}
		>
			{#each RANGES as r (r)}
				<ToggleGroup.Item value={r} class="tabular-nums">
					{t(`servers.range.${r}`)}
				</ToggleGroup.Item>
			{/each}
		</ToggleGroup.Root>
	{/if}
</div>
