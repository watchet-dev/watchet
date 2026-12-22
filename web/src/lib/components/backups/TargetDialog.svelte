<script lang="ts">
	// "Use own bucket" and "Use hub storage" (S14-UI-1): the bucket fields (none for the hub) and the
	// account password (and the authenticator code with two-factor sign-in on) for the confirm token of
	// `backup.target_propose`.
	import { ApiError } from '#lib/api/http.js';
	import CheckboxField from '#lib/components/common/CheckboxField.svelte';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import { isCodeError, needsCode } from '#lib/components/common/twofactor.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { errorMessage, fieldErrors } from '#lib/utils/errors.js';
	import { proposeTarget } from './data.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { probeMessage } from './probe.js';
	import { emptyBucketForm, missingFields, proposalOf } from './targets.js';

	type Props = {
		slug: string;
		kind: 'hub' | 'bucket';
		onClose: () => void;
		onDone: () => void;
	};
	let { slug, kind, onClose, onDone }: Props = $props();
	const workspaceId = $derived(
		auth.me?.memberships.find((m) => m.workspace.slug === slug)?.workspace.id ?? ''
	);

	const id = $props.id();
	let open = $state(true);
	let form = $state(emptyBucketForm());
	let password = $state('');
	let code = $state('');
	let busy = $state(false);
	let errors = $state<Record<string, string>>({});
	let pwError = $state<string>();
	let codeError = $state<string>();
	let message = $state('');

	const withCode = $derived(needsCode('backup.target_propose', auth.me?.user.totp ?? false));
	// The password and the code are cheap to retype and do not count as unsaved input.
	const dirty = $derived(kind === 'bucket' && changed(emptyBucketForm(), form));
	const ready = $derived(password.length > 0 && (!withCode || code.trim().length > 0));

	$effect(() => {
		if (!open) onClose();
	});

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy || !ready) return;
		errors = {};
		pwError = codeError = undefined;
		message = '';
		if (kind === 'bucket') {
			for (const k of missingFields(form)) errors[k] = t('common.field.required');
			if (Object.keys(errors).length) return;
		}
		busy = true;
		try {
			await proposeTarget(
				slug,
				workspaceId,
				proposalOf(kind, form),
				password,
				withCode ? code.trim() : ''
			);
			onDone();
			open = false;
		} catch (err) {
			if (err instanceof ApiError && ['password_invalid', 'invalid_credentials'].includes(err.code))
				pwError = errorMessage(err, 'backups');
			else if (isCodeError(err)) codeError = errorMessage(err, 'backups');
			else {
				errors = fieldErrors(err, 'backups');
				if (errors.region) errors.region = t('backups.target.region_invalid');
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
	title={kind === 'hub' ? t('backups.target.use_hub') : t('backups.target.use_bucket')}
	description={kind === 'hub' ? t('backups.target.hub_intro') : t('backups.target.bucket_intro')}
>
	<form id="{id}-form" class="flex flex-col gap-4" onsubmit={handleSubmit} novalidate>
		{#if kind === 'bucket'}
			<Field
				id="{id}-name"
				label={t('backups.target.name')}
				error={errors.name}
				help={t('backups.target.name_help')}
			>
				<Input
					id="{id}-name"
					bind:value={form.name}
					placeholder={t('backups.target.name_placeholder')}
					maxlength={60}
					aria-invalid={!!errors.name}
				/>
			</Field>
			<Field
				id="{id}-endpoint"
				label={t('backups.target.endpoint')}
				error={errors.endpoint}
				help={t('backups.target.endpoint_help')}
			>
				<Input
					id="{id}-endpoint"
					bind:value={form.endpoint}
					placeholder="https://s3.example.com"
					spellcheck="false"
					aria-invalid={!!errors.endpoint}
				/>
			</Field>
			<div class="grid grid-cols-2 gap-3">
				<Field id="{id}-bucket" label={t('backups.target.bucket')} error={errors.bucket}>
					<Input
						id="{id}-bucket"
						bind:value={form.bucket}
						spellcheck="false"
						aria-invalid={!!errors.bucket}
					/>
				</Field>
				<Field
					id="{id}-region"
					label={t('backups.target.region')}
					optional
					error={errors.region}
					help={t('backups.target.region_help')}
				>
					<Input
						id="{id}-region"
						bind:value={form.region}
						placeholder="us-east-1"
						spellcheck="false"
						aria-invalid={!!errors.region}
					/>
				</Field>
			</div>
			<Field
				id="{id}-prefix"
				label={t('backups.target.prefix')}
				optional
				error={errors.prefix}
				help={t('backups.target.prefix_help')}
			>
				<Input
					id="{id}-prefix"
					bind:value={form.prefix}
					spellcheck="false"
					aria-invalid={!!errors.prefix}
				/>
			</Field>
			<CheckboxField
				bind:checked={form.pathStyle}
				label={t('backups.target.path_style')}
				hint={t('backups.target.path_style_help')}
			/>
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
			<Callout tone="info">
				<p>{t('backups.target.delay_note')}</p>
				<p class="mt-1">{t('backups.target.versioning_note')}</p>
			</Callout>
		{:else}
			<Callout tone="info">{t('backups.target.delay_note')}</Callout>
		{/if}
		<PasswordField id="{id}-password" bind:value={password} error={pwError} />
		{#if withCode}<CodeField id="{id}-code" bind:value={code} error={codeError} />{/if}
		{#if message}<Callout tone="danger">{message}</Callout>{/if}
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
