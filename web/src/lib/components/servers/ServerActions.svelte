<script lang="ts">
	// Rotate token (confirm, then the new install command) and Delete (confirm) — routes 82, 83.
	import { goto } from '$app/navigation';
	import { api, ws } from '#lib/api/http.js';
	import type { Enrollment, Server } from '#lib/api/types/servers.js';
	import ConfirmPassword from '#lib/components/common/ConfirmPassword.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import InstallCommand from './InstallCommand.svelte';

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

<ConfirmPassword
	bind:open={() => isOpen('rotate'), close('rotate')}
	title={t('servers.rotate.title', { name: server.name })}
	action="server.rotate_token"
	target={server.id}
	confirmLabel={t('servers.rotate.submit')}
	onconfirm={handleRotate}
>
	{t('servers.rotate.text')}
</ConfirmPassword>
<ConfirmPassword
	bind:open={() => isOpen('delete'), close('delete')}
	title={t('servers.delete.title', { name: server.name })}
	action="server.delete"
	target={server.id}
	confirmLabel={t('servers.delete.submit')}
	danger
	onconfirm={handleDelete}
>
	{t('servers.delete.text')}
</ConfirmPassword>
<Dialog.Root bind:open={showCmd}>
	<!-- The install command is shown once: only the button closes it. -->
	<Dialog.Content
		class="sm:max-w-[40rem]"
		showCloseButton={false}
		interactOutsideBehavior="ignore"
		escapeKeydownBehavior="ignore"
	>
		<Dialog.Header><Dialog.Title>{t('servers.rotate.done')}</Dialog.Title></Dialog.Header>
		{#if enrollment}
			<InstallCommand {enrollment} docker={server.docker_enabled} {slug} serverId={server.id} />
			<Dialog.Footer>
				<Button onclick={() => (showCmd = false)}>{t('servers.close')}</Button>
			</Dialog.Footer>
		{/if}
	</Dialog.Content>
</Dialog.Root>
