<script lang="ts">
	// Destructive action behind a confirm token: the user re-enters the password (Stage 0 "Confirm
	// tokens"), then `onconfirm` runs the real request with the token.
	import { confirm } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errText } from './format.js';
	import Modal from './Modal.svelte';
	import { btn, input, label } from './ui.js';

	type Props = {
		open: boolean;
		title: string;
		text: string;
		action: string;
		target: string;
		submit: string;
		onconfirm: (token: string) => Promise<void>;
	};
	let { open = $bindable(), title, text, action, target, submit, onconfirm }: Props = $props();

	let password = $state('');
	let busy = $state(false);
	let error = $state('');

	$effect(() => {
		if (open) {
			password = '';
			error = '';
		}
	});

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await onconfirm(await confirm(password, action, target));
			open = false;
		} catch (err) {
			error = errText(err);
		} finally {
			busy = false;
		}
	}
</script>

<Modal bind:open {title}>
	<form id="confirm-{action}" onsubmit={handleSubmit}>
		<p class="mb-4 text-sm text-text-secondary">{text}</p>
		<label class={label} for="confirm-pw-{action}">{t('errors.confirm.password')}</label>
		<input
			id="confirm-pw-{action}"
			type="password"
			autocomplete="current-password"
			required
			class={input}
			aria-invalid={!!error}
			bind:value={password}
		/>
		{#if error}<p class="mt-1.5 text-xs text-danger">{error}</p>{/if}
	</form>
	{#snippet footer()}
		<button type="button" class={btn('secondary')} onclick={() => (open = false)}>
			{t('common.cancel')}
		</button>
		<button
			type="submit"
			form="confirm-{action}"
			class={btn('danger')}
			disabled={busy || !password}
		>
			{submit}
		</button>
	{/snippet}
</Modal>
