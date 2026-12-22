<script lang="ts">
	// "Replace key" (S14-TGT-11, S14-UI-1): a new access key for the workspace's own bucket, whose address stays as it
	// is, behind the confirm token of `backup.target_key`.
	import { ApiError } from '#lib/api/http.js';
	import type { Target } from '#lib/api/types/backups.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { isCodeError, needsCode } from '#lib/components/common/twofactor.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
	import { replaceTargetKey } from './data.js';
	import { probeMessage } from './probe.js';
	import { emptyKeyForm, missingKeyFields } from './targets.js';

	type Props = { slug: string; target: Target; onClose: () => void; onDone: () => void };
	let { slug, target, onClose, onDone }: Props = $props();
	const workspaceId = $derived(
		auth.me?.memberships.find((m) => m.workspace.slug === slug)?.workspace.id ?? ''
	);

	const id = $props.id();
	let open = $state(true);
	let form = $state(emptyKeyForm());
	let password = $state('');
	let code = $state('');
	let busy = $state(false);
	let errors = $state<Record<string, string>>({});
	let pwError = $state<string>();
	let codeError = $state<string>();
	let message = $state('');

	const withCode = $derived(needsCode('backup.target_key', auth.me?.user.totp ?? false));
	// The password and the code are cheap to retype and do not count as unsaved input.
	const dirty = $derived(changed(emptyKeyForm(), form));
	const ready = $derived(password.length > 0 && (!withCode || code.trim().length > 0));
	const address = $derived(
		[target.endpoint, target.bucket, target.prefix].filter(Boolean).join(' / ')
	);

	$effect(() => {
		if (!open) onClose();
	});

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy || !ready) return;
		errors = {};
		pwError = codeError = undefined;
		message = '';
		for (const k of missingKeyFields(form)) errors[k] = t('common.field.required');
		if (Object.keys(errors).length) return;
		busy = true;
		try {
			await replaceTargetKey(slug, workspaceId, form, password, withCode ? code.trim() : '');
			toast.success(t('backups.target.key_replaced'));
			onDone();
			open = false;
		} catch (err) {
			if (err instanceof ApiError && ['password_invalid', 'invalid_credentials'].includes(err.code))
				pwError = errorMessage(err, 'backups');
			else if (isCodeError(err)) codeError = errorMessage(err, 'backups');
			else {
				errors = fieldErrors(err, 'backups');
				message =
					probeMessage(err) ?? (Object.keys(errors).length ? '' : errorMessage(err, 'backups'));
			}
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
	title={t('backups.target.replace_key')}
	description={t('backups.target.key_intro')}
>
	<form id="{id}-form" class="flex flex-col gap-4" onsubmit={handleSubmit} novalidate>
		<p class="font-mono text-xs break-all text-text-secondary">{address}</p>
		<div class="grid grid-cols-2 gap-3">
			<Field id="{id}-key" label={t('backups.target.access_key')} error={errors.access_key_id}>
				<Input
					id="{id}-key"
					bind:value={form.accessKeyId}
					autocomplete="off"
					spellcheck="false"
					aria-invalid={!!errors.access_key_id}
				/>
			</Field>
			<Field
				id="{id}-secret"
				label={t('backups.target.secret_key')}
				error={errors.secret_access_key}
			>
				<Input
					id="{id}-secret"
					type="password"
					bind:value={form.secretAccessKey}
					autocomplete="new-password"
					aria-invalid={!!errors.secret_access_key}
				/>
			</Field>
		</div>
		<PasswordField id="{id}-password" bind:value={password} error={pwError} />
		{#if withCode}<CodeField id="{id}-code" bind:value={code} error={codeError} />{/if}
		{#if message}<Callout tone="danger">{message}</Callout>{/if}
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" disabled={busy} onclick={close}>
			{t('common.cancel')}
		</Button>
		<Button type="submit" form="{id}-form" loading={busy} disabled={!ready}>
			{t('backups.target.replace_key')}
		</Button>
	{/snippet}
</Modal>
