<script lang="ts">
	// Turning TOTP off and making new recovery codes (S18-ENR-3, S18-ENR-4): the password and an
	// authenticator code; with `recovery` a recovery code also counts (turning off only). A wrong
	// password or code is shown on its field.
	import { ApiError } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import { isCodeError } from '#lib/components/common/twofactor.js';
	import { Button } from '#lib/components/ui/button/index.js';

	type Props = {
		open: boolean;
		title: string;
		description: string;
		confirmLabel: string;
		danger?: boolean;
		recovery?: boolean;
		onconfirm: (password: string, code: string) => Promise<void>;
	};
	let {
		open = $bindable(),
		title,
		description,
		confirmLabel,
		danger = false,
		recovery = false,
		onconfirm
	}: Props = $props();

	const id = $props.id();
	let password = $state('');
	let code = $state('');
	let errors = $state<{ password?: string; code?: string }>({});
	let message = $state<string>();
	let busy = $state(false);

	$effect(() => {
		if (open) {
			password = code = '';
			errors = {};
			message = undefined;
		}
	});

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy || !password || !code.trim()) return;
		busy = true;
		errors = {};
		message = undefined;
		try {
			await onconfirm(password, code.trim());
			open = false;
		} catch (err) {
			if (err instanceof ApiError && err.code === 'password_invalid')
				errors = { password: errorMessage(err, 'account') };
			else if (isCodeError(err)) errors = { code: errorMessage(err, 'account') };
			else message = errorMessage(err, 'account');
		} finally {
			busy = false;
		}
	}
</script>

<Modal bind:open {title} {description} size="sm" {busy}>
	<form id="{id}-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
		<PasswordField id="{id}-password" bind:value={password} error={errors.password} />
		<CodeField id="{id}-code" bind:value={code} error={errors.code} {recovery} />
		{#if message}<Callout tone="danger">{message}</Callout>{/if}
	</form>
	{#snippet footer()}
		<Button variant="ghost" disabled={busy} onclick={() => (open = false)}>
			{t('common.cancel')}
		</Button>
		<Button
			type="submit"
			form="{id}-form"
			variant={danger ? 'destructive' : 'default'}
			loading={busy}
			disabled={!password || !code.trim()}
		>
			{confirmLabel}
		</Button>
	{/snippet}
</Modal>
