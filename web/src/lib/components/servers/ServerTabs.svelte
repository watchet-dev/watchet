<script lang="ts">
	import type { Latest } from '#lib/api/types/servers.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import RangePicker from './RangePicker.svelte';
	import type { Tab } from './metrics.js';
	import type { View } from './range.js';

	type Props = {
		tab: Tab;
		tabs: Tab[];
		view: View;
		latest: Latest | undefined;
		onselect: (tab: Tab) => void;
	};
	let { tab, tabs, view = $bindable(), latest, onselect }: Props = $props();

	const counts: Partial<Record<Tab, number>> = $derived({
		containers: latest?.containers.length,
		disks: latest?.disks.length
	});
</script>

<div class="border-b border-border-subtle">
	<!-- The panels render in ServerPage, which keeps the tab in the URL. -->
	<Tabs.Root
		bind:value={
			() => tab,
			(v) => {
				const next = tabs.find((x) => x === v);
				if (next) onselect(next);
			}
		}
	>
		<Tabs.List variant="line">
			{#each tabs as x (x)}
				<Tabs.Trigger value={x}>
					{t(`servers.tab.${x}`)}
					{#if counts[x]}<span class="text-xs text-text-tertiary tabular-nums">
							{counts[x]}
						</span>{/if}
				</Tabs.Trigger>
			{/each}
		</Tabs.List>
	</Tabs.Root>
</div>
<!-- The window drives the charts and the disk history. -->
{#if tab === 'overview' || tab === 'disks'}<RangePicker bind:view />{/if}
