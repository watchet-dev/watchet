<script lang="ts">
	import type { Latest, Server } from '#lib/api/types/servers.js';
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
		...(canWrite
			? [
					{ id: 'thresholds' as const, n: null },
					{ id: 'settings' as const, n: null }
				]
			: [])
	] satisfies { id: Tab; n: number | null }[]);
</script>

<div class="flex items-end justify-between border-b border-border-subtle">
	<div class="flex gap-6" role="tablist">
		{#each tabs as x (x.id)}
			<button
				role="tab"
				aria-selected={tab === x.id}
				class="-mb-px flex items-center gap-1.5 border-b-2 pb-2.5 text-sm font-medium {tab === x.id
					? 'border-brand-blue text-text-primary'
					: 'border-transparent text-text-secondary hover:text-text-primary'}"
				onclick={() => (tab = x.id)}
			>
				{t(`servers.tab.${x.id}`)}
				{#if x.n}<span class="text-xs text-text-tertiary tabular-nums">{x.n}</span>{/if}
			</button>
		{/each}
	</div>
	{#if tab === 'overview'}
		<div class="mb-2 flex h-8 items-center gap-0.5 rounded-sm border border-border-default p-0.5">
			{#each RANGES as r (r)}
				<button
					class="h-6 rounded-sm px-2.5 text-[13px] font-medium tabular-nums {range === r
						? 'bg-surface-selected text-text-primary'
						: 'text-text-secondary hover:text-text-primary'}"
					onclick={() => (range = r)}
				>
					{t(`servers.range.${r}`)}
				</button>
			{/each}
		</div>
	{/if}
</div>
