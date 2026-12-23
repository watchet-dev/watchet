<script lang="ts">
	// "Use SFTP server" (S19-UI-1): the server's address, the sign-in, its host key to confirm, and the account password
	// (with the authenticator code when two-factor sign-in is on) for the confirm token of `backup.target_propose`.
	import Callout from '#lib/components/common/Callout.svelte';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import { needsCode } from '#lib/components/common/twofactor.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { proposeTarget } from './data.js';
	import HostKeyCheck from './HostKeyCheck.svelte';
	import { dialogErrors, type DialogErrors } from './probe.js';
	import { emptyServerForm, missingServerFields, portOf, serverProposal } from './serverForm.js';
	import ServerSignIn from './ServerSignIn.svelte';

	type Props = { slug: string; onClose: () => void; onDone: () => void };
	let { slug, onClose, onDone }: Props = $props();
	const workspaceId = $derived(
		auth.me?.memberships.find((m) => m.workspace.slug === slug)?.workspace.id ?? ''
	);

	const id = $props.id();
	const none: DialogErrors = { fields: {}, message: '' };
	let open = $state(true);
	let form = $state(emptyServerForm());
	let hostKey = $state('');
	let password = $state('');
	let code = $state('');
	let busy = $state(false);
	let problem = $state<DialogErrors>(none);

	const errors = $derived(problem.fields);
	const withCode = $derived(needsCode('backup.target_propose', auth.me?.user.totp ?? false));
	// The account password and the code are cheap to retype and do not count as unsaved input.
	const dirty = $derived(changed(emptyServerForm(), form));
	const ready = $derived(password.length > 0 && (!withCode || code.trim().length > 0));

	$effect(() => {
		if (!open) onClose();
	});

	function check(): Record<string, string> {
		const out: Record<string, string> = {};
		for (const k of missingServerFields(form)) out[k] = t('common.field.required');
		if (portOf(form.port) == null) out.port = t('backups.server.port_invalid');
		if (!hostKey) out.host_key = t('backups.server.key_required');
		return out;
	}

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy || !ready) return;
		problem = { fields: check(), message: '' };
		if (Object.keys(problem.fields).length) return;
		busy = true;
		try {
			await proposeTarget(
				slug,
				workspaceId,
				serverProposal(form, hostKey),
				password,
				withCode ? code.trim() : ''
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

{#snippet text(
	field: 'name' | 'host' | 'port' | 'username' | 'path',
	placeholder: string,
	help?: string,
	optional = false
)}
	<Field
		id="{id}-{field}"
		label={t(`backups.server.${field}`)}
		error={errors[field]}
		{help}
		{optional}
	>
		<Input
			id="{id}-{field}"
			bind:value={form[field]}
			{placeholder}
			autocomplete="off"
			spellcheck="false"
			aria-invalid={!!errors[field]}
		/>
	</Field>
{/snippet}

<Modal
	bind:open
	size="lg"
	{busy}
	{dirty}
	title={t('backups.target.use_server')}
	description={t('backups.server.intro')}
>
	<form id="{id}-form" class="flex flex-col gap-4" onsubmit={handleSubmit} novalidate>
		{@render text('name', t('backups.target.name_placeholder'), t('backups.target.name_help'))}
		<div class="grid grid-cols-[1fr_6rem] gap-3">
			{@render text('host', 'nas.example.com')}
			{@render text('port', '22')}
		</div>
		<div class="grid gap-3 sm:grid-cols-2">
			{@render text('username', 'backup')}
			{@render text('path', 'watchet', t('backups.server.path_help'), true)}
		</div>
		<ServerSignIn {slug} bind:form={() => form, (v) => Object.assign(form, v)} {errors} />
		<HostKeyCheck
			{slug}
			host={form.host}
			port={portOf(form.port)}
			bind:accepted={hostKey}
			error={errors.host_key}
		/>
		<Callout tone="info">
			<p>{t('backups.target.delay_note')}</p>
			<p class="mt-1">{t('backups.server.trash_note')}</p>
		</Callout>
		<PasswordField id="{id}-account" bind:value={password} error={problem.password} />
		{#if withCode}<CodeField id="{id}-code" bind:value={code} error={problem.code} />{/if}
		{#if errors.kind}<Callout tone="danger">{errors.kind}</Callout>{/if}
		{#if problem.message}<Callout tone="danger">{problem.message}</Callout>{/if}
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" disabled={busy} onclick={close}>
			{t('common.cancel')}
		</Button>
		<Button type="submit" form="{id}-form" loading={busy} disabled={!ready}>
			{t('backups.target.propose')}
		</Button>
	{/snippet}
</Modal>
