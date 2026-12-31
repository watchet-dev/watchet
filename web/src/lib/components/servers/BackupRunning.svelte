<script lang="ts">
	// Shown in the dialogs that restart the agent while a backup of the server runs or waits: the restart stops it, and
	// the agent starts it again from the beginning (S7-UI-2).
	import { api, type Page } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Command } from '#lib/api/types/servers.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { commandsPath } from './commands.js';

	type Props = { slug: string; id: string };
	let { slug, id }: Props = $props();

	const running = poll(
		(signal) =>
			api.get<Page<Command>>(commandsPath(slug, id, { name: 'backup.run', state: 'acked' }), {
				signal
			}),
		10_000
	);
	$effect(() => running.start());
</script>

{#if running.data?.items.length}
	<Callout tone="warning">{t('servers.update.backup_running')}</Callout>
{/if}
