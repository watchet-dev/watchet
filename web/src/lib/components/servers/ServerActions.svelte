<script lang="ts">
	// Rotate token (confirm, then the new install command) and Delete (confirm) — routes 82, 83.
	import { goto } from '$app/navigation';
	import { api, ws } from '#lib/api/http.js';
	import type { Enrollment, Server } from '#lib/api/types/servers.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import InstallCommand from './InstallCommand.svelte';
	import Modal from './Modal.svelte';
	import { btn } from './ui.js';

	type Props = {
		slug: string;
		server: Server;
		mode: 'rotate' | 'delete' | null;
		onrotated: () => void;
	};
	let { slug, server, mode = $bindable(), onrotated }: Props = $props();

	let enrollment = $state<Enrollment | null>(null);
	let showCmd = $state(false);

	const isOpen = (m: 'rotate' | 'delete') => mode === m;
	const close = (m: 'rotate' | 'delete') => (v: boolean) => {
		if (!v && mode === m) mode = null;
	};

	async function handleRotate(token: string) {
		enrollment = await api.post<Enrollment>(
			ws(slug, `/servers/${server.id}/rotate-token`),
			undefined,
			{
				confirm: token
			}
		);
		showCmd = true;
		onrotated();
	}

	async function handleDelete(token: string) {
		await api.del(ws(slug, `/servers/${server.id}`), { confirm: token });
		await goto(ws(slug, '/servers'));
	}
</script>

<ConfirmDialog
	bind:open={() => isOpen('rotate'), close('rotate')}
	title={t('servers.rotate.title', { name: server.name })}
	text={t('servers.rotate.text')}
	action="server.rotate_token"
	target={server.id}
	cta={t('servers.rotate.submit')}
	onconfirm={handleRotate}
/>
<ConfirmDialog
	bind:open={() => isOpen('delete'), close('delete')}
	title={t('servers.delete.title', { name: server.name })}
	text={t('servers.delete.text')}
	action="server.delete"
	target={server.id}
	cta={t('servers.delete.submit')}
	onconfirm={handleDelete}
/>
<Modal bind:open={showCmd} title={t('servers.rotate.done')} width={640}>
	{#if enrollment}
		<InstallCommand {enrollment} docker={server.docker_enabled} {slug} serverId={server.id} />
		<div class="mt-6 flex justify-end">
			<button class={btn.primary} onclick={() => (showCmd = false)}>{t('servers.close')}</button>
		</div>
	{/if}
</Modal>
