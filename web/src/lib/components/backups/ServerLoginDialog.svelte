<script lang="ts">
	// "Change sign-in" and "Review the new key" (S19-TGT-7, S19-UI-1): another key or password, or a changed host key,
	// for the workspace's SFTP server, whose address stays as it is, behind the confirm token of `backup.target_key`.
	import type { Target, TargetLogin } from '#lib/api/types/backups.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { needsCode } from '#lib/components/common/twofactor.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { replaceTargetLogin } from './data.js';
	import HostKeyCheck from './HostKeyCheck.svelte';
	import { dialogErrors, type DialogErrors } from './probe.js';
	import { emptyLoginForm, loginOf, missingLoginFields, serverAddress } from './serverForm.js';
	import ServerSignIn from './ServerSignIn.svelte';

	type Props = {
		slug: string;
		target: Target;
		change: 'login' | 'host_key';
		onClose: () => void;
		onDone: () => void;
	};
	let { slug, target, change, onClose, onDone }: Props = $props();
	const workspaceId = $derived(
		auth.me?.memberships.find((m) => m.workspace.slug === slug)?.workspace.id ?? ''
	);

	const id = $props.id();
	let open = $state(true);
	let form = $state(emptyLoginForm());
	let hostKey = $state('');
	let password = $state('');
	let code = $state('');
	let busy = $state(false);
	let problem = $state<DialogErrors>({ fields: {}, message: '' });

	const withCode = $derived(needsCode('backup.target_key', auth.me?.user.totp ?? false));
	const dirty = $derived(changed(emptyLoginForm(), form));
	const ready = $derived(password.length > 0 && (!withCode || code.trim().length > 0));

	$effect(() => {
		if (!open) onClose();
	});

	function check(): Record<string, string> {
		if (change === 'host_key') return hostKey ? {} : { host_key: t('backups.server.key_required') };
		return Object.fromEntries(missingLoginFields(form).map((k) => [k, t('common.field.required')]));
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy || !ready) return;
		problem = { fields: check(), message: '' };
		if (Object.keys(problem.fields).length) return;
		const body: TargetLogin = change === 'login' ? loginOf(form) : { host_key: hostKey };
		busy = true;
		try {
			await replaceTargetLogin(slug, workspaceId, body, password, withCode ? code.trim() : '');
			toast.success(
				t(change === 'login' ? 'backups.server.login_changed' : 'backups.server.key_accepted')
			);
			onDone();
			open = false;
		} catch (err) {
			problem = dialogErrors(err);
		} finally {
			busy = false;
			password = code = '';
		}
	}
</script>

<Modal
	bind:open
	size="lg"
	{busy}
	{dirty}
	title={t(change === 'login' ? 'backups.server.change_login' : 'backups.server.review_key')}
	description={t(change === 'login' ? 'backups.server.login_intro' : 'backups.server.review_intro')}
>
	<form id="{id}-form" class="flex flex-col gap-4" onsubmit={handleSubmit} novalidate>
		<p class="font-mono text-xs break-all text-text-secondary">
			{target.username}@{serverAddress(target)}
		</p>
		{#if change === 'login'}
			<ServerSignIn {slug} bind:form errors={problem.fields} />
		{:else}
			<HostKeyCheck
				{slug}
				host={target.host}
				port={target.port}
				previous={target.host_fingerprint}
				bind:accepted={hostKey}
				error={problem.fields.host_key}
			/>
		{/if}
		<PasswordField id="{id}-account" bind:value={password} error={problem.password} />
		{#if withCode}<CodeField id="{id}-code" bind:value={code} error={problem.code} />{/if}
		{#if problem.message}<Callout tone="danger">{problem.message}</Callout>{/if}
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" disabled={busy} onclick={close}>
			{t('common.cancel')}
		</Button>
		<Button type="submit" form="{id}-form" loading={busy} disabled={!ready}>
			{t(change === 'login' ? 'backups.server.change_login' : 'backups.server.accept_key')}
		</Button>
	{/snippet}
</Modal>
