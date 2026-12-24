<script lang="ts">
	// "Outdated" or "Update available" of a server's agent. When the hub has a release to install, the
	// badge leads to the Commands tab, where the update button is.
	import { ws } from '#lib/api/http.js';
	import type { Server } from '#lib/api/types/servers.js';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { slug: string; server: Server };
	let { slug, server }: Props = $props();
</script>

{#if server.outdated || server.update_available}
	<StatusBadge
		tone="info"
		dot={false}
		title={server.agent_version}
		href={server.update_available ? ws(slug, `/servers/${server.id}?tab=commands`) : undefined}
	>
		{t(server.outdated ? 'servers.outdated' : 'servers.update.badge')}
	</StatusBadge>
{/if}
