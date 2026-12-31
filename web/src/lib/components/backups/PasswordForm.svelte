<script lang="ts">
	// Re-enter the account password for a confirmed action (stage-0 "Confirm tokens"), and the
	// authenticator code when `action` needs one (S18-CNF-1).
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import { isCodeError, needsCode } from '#lib/components/common/twofactor.js';

	type Props = {
		submitLabel: string;
		danger?: boolean;
		/** The confirm action, to know whether it needs a code. */
		action?: string;
		/** The request runs, so the dialog must not close. */
		busy?: boolean;
		onSubmit: (password: string, code: string) => Promise<void>;
		onCancel: () => void;
	};
	let {
		submitLabel,
		danger = false,
		action,
		busy = $bindable(false),
		onSubmit,
		onCancel
	}: Props = $props();

	let password = $state('');
	let code = $state('');
	let error = $state('');
	let codeError = $state('');
	const withCode = $derived(needsCode(action, auth.me?.user.totp ?? false));

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!password || (withCode && !code.trim())) return;
		busy = true;
		error = codeError = '';
		try {
			await onSubmit(password, withCode ? code : '');
		} catch (err) {
			if (isCodeError(err)) {
				codeError = errorMessage(err, 'backups');
				if (!withCode) void auth.load(); // TOTP was turned on in another tab
			} else error = errorMessage(err, 'backups');
		} finally {
			busy = false;
			password = code = '';
		}
	}
</script>

<form onsubmit={handleSubmit} class="flex flex-col gap-4">
	<PasswordField id="backups-password" bind:value={password} error={error || undefined} />
	{#if withCode}
		<CodeField id="backups-code" bind:value={code} error={codeError || undefined} />
	{/if}
	<div class="mt-1 flex justify-end gap-2">
		<Button variant="ghost" disabled={busy} onclick={onCancel}>{t('common.cancel')}</Button>
		<Button
			variant={danger ? 'destructive' : 'default'}
			type="submit"
			loading={busy}
			disabled={!password || (withCode && !code.trim())}
		>
			{submitLabel}
		</Button>
	</div>
</form>
