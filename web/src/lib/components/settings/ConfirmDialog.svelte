<script lang="ts">
	// Confirmation of a dangerous action: names the object, asks for the password when the route
	// needs a confirm token (`action`), keeps the button disabled until the input is valid.
	import type { Snippet } from 'svelte';
	import Button from './Button.svelte';
	import Callout from './Callout.svelte';
	import Modal from './Modal.svelte';
	import PasswordField from './PasswordField.svelte';
	import { withConfirm } from './confirm.js';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = {
		open: boolean;
		title: string;
		description?: string;
		confirmLabel: string;
		tone?: 'danger' | 'primary' | 'success';
		/** Confirm-token action and target; without it no password is asked. */
		confirmAction?: { action: string; target: string };
		onconfirm: (token: string | undefined) => Promise<void>;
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
		children
	}: Props = $props();

	let password = $state('');
	let pwError = $state<string>();
	let message = $state<string>();
	let busy = $state(false);

	$effect(() => {
		if (open) {
			password = '';
			pwError = undefined;
			message = undefined;
		}
	});

	const ready = $derived(!confirmAction || password.length > 0);

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!ready || busy) return;
		busy = true;
		pwError = message = undefined;
		const r = await withConfirm(
			password,
			confirmAction?.action,
			confirmAction?.target ?? '',
			onconfirm
		);
		busy = false;
		if (r.ok) open = false;
		else {
			pwError = r.password;
			message = r.message ?? Object.values(r.fields)[0];
		}
	}
</script>

<Modal bind:open {title} {description} width="sm" {busy}>
	<form id="confirm-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
		{@render children?.()}
		{#if confirmAction}<PasswordField bind:value={password} error={pwError} />{/if}
		{#if message}<Callout tone="danger">{message}</Callout>{/if}
	</form>
	{#snippet footer()}
		<Button variant="ghost" disabled={busy} onclick={() => (open = false)}>
			{t('common.cancel')}
		</Button>
		<Button type="submit" form="confirm-form" variant={tone} loading={busy} disabled={!ready}>
			{confirmLabel}
		</Button>
	{/snippet}
</Modal>
