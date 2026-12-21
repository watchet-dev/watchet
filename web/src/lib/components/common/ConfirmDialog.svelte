<script lang="ts">
	// Confirmation of an action (docs/design/app.md "Dialogs"): names the object, asks for the
	// password when the route needs a confirm token (`confirmAction`) and the authenticator code when
	// the action needs one (S18-CNF-1), keeps the button disabled until the input is valid, and shows
	// a failure inside the dialog.
	import type { Snippet } from 'svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import Callout from './Callout.svelte';
	import Modal from './Modal.svelte';
	import CodeField from './CodeField.svelte';
	import PasswordField from './PasswordField.svelte';
	import { withConfirm } from './confirm.js';
	import { needsCode } from './twofactor.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		confirmLabel: string;
		tone?: 'danger' | 'primary' | 'success';
		/** Confirm-token action and target; without it no password is asked. */
		confirmAction?: { action: string; target: string };
		onconfirm: (token: string | undefined) => Promise<void>;
		/** Area whose error texts apply (utils/errors.ts). */
		scope?: string;
		children?: Snippet;
	};
	let {
		open = $bindable(),
		title,
		description,
		confirmLabel,
		tone = 'danger',
		confirmAction,
		onconfirm,
		scope,
		children
	}: Props = $props();

	const id = $props.id();
	let password = $state('');
	let code = $state('');
	let pwError = $state<string>();
	let codeError = $state<string>();
	let message = $state<string>();
	let busy = $state(false);

	$effect(() => {
		if (open) {
			password = code = '';
			pwError = codeError = undefined;
			message = undefined;
		}
	});

	const withCode = $derived(needsCode(confirmAction?.action, auth.me?.user.totp ?? false));
	const ready = $derived(
		!confirmAction || (password.length > 0 && (!withCode || code.trim().length > 0))
	);
	const variants = { danger: 'destructive', primary: 'default', success: 'success' } as const;

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!ready || busy) return;
		busy = true;
		pwError = codeError = message = undefined;
		const r = await withConfirm(
			password,
			confirmAction?.action,
			confirmAction?.target ?? '',
			onconfirm,
			scope,
			withCode ? code : ''
		);
		busy = false;
		if (r.ok) open = false;
		else {
			pwError = r.password;
			codeError = r.code;
			message = r.message ?? Object.values(r.fields)[0];
		}
	}
</script>

<Modal bind:open {title} {description} size="sm" {busy}>
	<form id="{id}-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
		{@render children?.()}
		{#if confirmAction}
			<PasswordField id="{id}-password" bind:value={password} error={pwError} />
			{#if withCode}<CodeField id="{id}-code" bind:value={code} error={codeError} />{/if}
		{/if}
		{#if message}<Callout tone="danger">{message}</Callout>{/if}
	</form>
	{#snippet footer()}
		<Button variant="ghost" disabled={busy} onclick={() => (open = false)}>
			{t('common.cancel')}
		</Button>
		<Button
			type="submit"
			form="{id}-form"
			variant={variants[tone]}
			loading={busy}
			disabled={!ready}
		>
			{confirmLabel}
		</Button>
	{/snippet}
</Modal>
