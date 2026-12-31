<script lang="ts">
	// "Update agent": the reinstall command for an agent older than the hub (S1-SRV-12). The command comes with
	// the server itself; the dialog only asks whether a backup runs.
	import ArrowUpCircle from '@lucide/svelte/icons/circle-arrow-up';
	import type { Server } from '#lib/api/types/servers.js';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import BackupRunning from './BackupRunning.svelte';

	type Props = { slug: string; server: Server };
	let { slug, server }: Props = $props();

	let open = $state(false);
</script>

<Button variant="outline" onclick={() => (open = true)}>
	<ArrowUpCircle />{t('servers.update.button')}
</Button>
<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-[40rem]">
		<Dialog.Header>
			<Dialog.Title>{t('servers.update.title', { name: server.name })}</Dialog.Title>
			<Dialog.Description>
				{t('servers.update.text', { agent: server.agent_version })}
			</Dialog.Description>
		</Dialog.Header>
		<CodeBlock code={server.update_cmd} />
		<BackupRunning {slug} id={server.id} />
		<Dialog.Footer>
			<Button onclick={() => (open = false)}>{t('servers.close')}</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
