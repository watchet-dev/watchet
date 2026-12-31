<script lang="ts">
	// The read-mostly tabs of the server page: containers, disks, incidents and commands.
	import type { Container, Latest, Server, ServerAlertKind } from '#lib/api/types/servers.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import CommandsPanel from './CommandsPanel.svelte';
	import ContainerHistory from './ContainerHistory.svelte';
	import ContainersTable from './ContainersTable.svelte';
	import DiskList from './DiskList.svelte';
	import IncidentList from './IncidentList.svelte';
	import { limit, type Effective } from './metrics.js';
	import type { View } from './range.js';

	type Props = {
		tab: 'containers' | 'disks' | 'incidents' | 'commands';
		slug: string;
		server: Server;
		latest: Latest | undefined;
		view: View;
		eff: Record<ServerAlertKind, Effective> | null;
	};
	let { tab, slug, server, latest, view, eff }: Props = $props();

	let historyOf = $state.raw<Container>();
	let historyOpen = $state(false);
	/** A container that is missing from the list, as one that is being replaced, keeps its drawer without the figures. */
	const container = $derived(
		latest?.containers.find((c) => c.name === historyOf?.name) ??
			(historyOf && { ...historyOf, cpu: null, mem_used: null })
	);

	function handleHistory(c: Container) {
		historyOf = c;
		historyOpen = true;
	}
</script>

{#if tab === 'containers'}
	<Card.Root class="py-2">
		<Card.Content>
			<ContainersTable
				docker={latest?.docker ?? null}
				containers={latest?.containers ?? []}
				onhistory={handleHistory}
			/>
		</Card.Content>
	</Card.Root>
	{#if container}
		<ContainerHistory bind:open={historyOpen} {slug} {server} {container} />
	{/if}
{:else if tab === 'disks'}
	<Card.Root class="max-w-[45rem]">
		<Card.Content class="pt-5">
			<DiskList
				{slug}
				id={server.id}
				disks={latest?.disks ?? []}
				partial={latest?.disks_partial ?? false}
				limit={limit(eff, 'disk')}
				{view}
			/>
		</Card.Content>
	</Card.Root>
{:else if tab === 'incidents'}
	<IncidentList {slug} id={server.id} canWrite={auth.isDeveloper(slug)} />
{:else}
	<CommandsPanel
		current={server.agent_version}
		release={server.release_version ?? ''}
		{slug}
		id={server.id}
		canWrite={auth.can(slug, 'servers.commands')}
	/>
{/if}
