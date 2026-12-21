<script lang="ts">
	// The SMTP form of Admin → Settings → Email (S15-SMTP-1, S15-UI-3): server, port, security, user,
	// password (never shown, empty keeps it), sender and the hub's daily limit with the emails of
	// the last 24 hours. Remove clears the server and keeps the limit. Both ask for a confirmation
	// (S15-SMTP-4).
	import { untrack } from 'svelte';
	import { api } from '#lib/api/http.js';
	import type { SMTPSettings } from '#lib/api/types/admin.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import NumberInput from '#lib/components/common/NumberInput.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import {
		DAILY_LIMIT_MAX,
		portFor,
		smtpBody,
		smtpDraft,
		smtpErrors,
		type SMTPErrors
	} from './smtp.js';

	type Props = { settings: SMTPSettings; onsaved: () => Promise<void> };
	let { settings, onsaved }: Props = $props();

	let draft = $state(untrack(() => smtpDraft(settings)));
	let errors = $state<SMTPErrors>({});
	let saveOpen = $state(false);
	let removeOpen = $state(false);

	const securities = [
		{ value: 'starttls', label: 'STARTTLS' },
		{ value: 'tls', label: 'TLS' }
	];

	function setSecurity(v: string) {
		draft.security = v === 'tls' ? 'tls' : 'starttls';
		draft.port = portFor(draft.security, draft.port);
	}

	function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		errors = {};
		saveOpen = true;
	}

	// A refused field is shown on the field, so the dialog closes; any other failure stays in the dialog.
	async function handleSave(token: string | undefined) {
		try {
			draft = smtpDraft(
				await api.put<SMTPSettings>('/hub/smtp', smtpBody(draft), { confirm: token })
			);
		} catch (err) {
			const refused = smtpErrors(err);
			if (refused.form) throw err;
			errors = refused;
			return;
		}
		toast.success(t('admin.smtp.saved'));
		await onsaved();
	}

	async function handleRemove(token: string | undefined) {
		await api.del('/hub/smtp', { confirm: token });
		await onsaved();
		draft = { ...draft, host: '', user: '', password: '', from: '' };
	}
</script>

<form class="space-y-4" onsubmit={handleSubmit} novalidate>
	<div class="grid grid-cols-[1fr_7rem_9rem] gap-3">
		<Field id="smtp-host" label={t('admin.smtp.host')} error={errors.host}>
			<Input
				id="smtp-host"
				class="font-mono"
				bind:value={draft.host}
				maxlength={253}
				placeholder="smtp.example.com"
				aria-invalid={!!errors.host}
				aria-describedby={errors.host ? 'smtp-host-error' : undefined}
			/>
		</Field>
		<Field id="smtp-port" label={t('admin.smtp.port')} error={errors.port}>
			<NumberInput id="smtp-port" min={1} max={65535} step={1} bind:value={draft.port} />
		</Field>
		<Field id="smtp-security" label={t('admin.smtp.security')} error={errors.security}>
			<SelectInput
				id="smtp-security"
				options={securities}
				bind:value={() => draft.security, setSecurity}
			/>
		</Field>
	</div>
	<p class="-mt-2 text-xs text-text-tertiary">{t('admin.smtp.security_help')}</p>
	<div class="grid grid-cols-2 gap-3">
		<Field
			id="smtp-user"
			label={t('admin.smtp.user')}
			help={t('admin.smtp.user_help')}
			error={errors.user}
		>
			<Input id="smtp-user" autocomplete="off" bind:value={draft.user} maxlength={254} />
		</Field>
		<Field
			id="smtp-password"
			label={t('admin.smtp.password')}
			help={settings.password ? t('admin.smtp.password_keep') : t('admin.smtp.password_help')}
			error={errors.password}
		>
			<Input
				id="smtp-password"
				type="password"
				autocomplete="new-password"
				bind:value={draft.password}
				maxlength={512}
				placeholder={settings.password}
				disabled={!draft.user.trim()}
				aria-invalid={!!errors.password}
				aria-describedby={errors.password ? 'smtp-password-error' : undefined}
			/>
		</Field>
	</div>
	<Field
		id="smtp-from"
		label={t('admin.smtp.from')}
		help={t('admin.smtp.from_help')}
		error={errors.from}
	>
		<Input
			id="smtp-from"
			type="email"
			bind:value={draft.from}
			maxlength={254}
			placeholder="watchet@example.com"
			aria-invalid={!!errors.from}
			aria-describedby={errors.from ? 'smtp-from-error' : undefined}
		/>
	</Field>
	<Field
		id="smtp-limit"
		label={t('admin.smtp.limit')}
		help={t('admin.smtp.limit_help', { n: settings.sent_24h })}
		error={errors.daily_limit}
	>
		<NumberInput
			id="smtp-limit"
			class="w-40"
			min={0}
			max={DAILY_LIMIT_MAX}
			step={1}
			bind:value={draft.daily_limit}
		/>
	</Field>
	<div class="flex items-center gap-3">
		<Button type="submit">{t('common.save')}</Button>
		{#if settings.host}
			<Button variant="ghost" onclick={() => (removeOpen = true)}>{t('admin.smtp.remove')}</Button>
		{/if}
	</div>
</form>
<ConfirmDialog
	bind:open={saveOpen}
	title={t('admin.smtp.save_title')}
	description={t('admin.smtp.save_text')}
	confirmLabel={t('common.save')}
	tone="primary"
	confirmAction={{ action: 'smtp.update', target: 'global' }}
	scope="admin.smtp"
	onconfirm={handleSave}
/>
<ConfirmDialog
	bind:open={removeOpen}
	title={t('admin.smtp.remove_title')}
	description={t('admin.smtp.remove_text')}
	confirmLabel={t('admin.smtp.remove')}
	tone="danger"
	confirmAction={{ action: 'smtp.delete', target: 'global' }}
	scope="admin.smtp"
	onconfirm={handleRemove}
/>
