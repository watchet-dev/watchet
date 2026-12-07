<script lang="ts">
	// Password confirmation for actions that need a confirm token (04-security.md "Confirm tokens").
	// The confirm button stays disabled until a password is typed; `onconfirm` gets the token.
	import { ApiError, confirm } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import ErrorCallout from './ErrorCallout.svelte';
	import Modal from './Modal.svelte';
	import { btn, input, label } from './ui.js';

	type Props = {
		open: boolean;
		title: string;
		text: string;
		action: string;
		target: string;
		cta: string;
		onconfirm: (token: string) => Promise<void>;
	};
	let { open = $bindable(), title, text, action, target, cta, onconfirm }: Props = $props();

	let password = $state('');
	let busy = $state(false);
	let error = $state<unknown>(null);
	const wrong = $derived(error instanceof ApiError && error.code === 'invalid_credentials');
	const danger = $derived(action.endsWith('delete'));

	$effect(() => {
		if (!open) {
			password = '';
			error = null;
		}
	});

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = null;
		try {
			await onconfirm(await confirm(password, action, target));
			open = false;
		} catch (x) {
			error = x;
		} finally {
			busy = false;
		}
	}
</script>

<Modal bind:open {title} description={text} width={400}>
	<form class="space-y-4" onsubmit={handleSubmit}>
		<label class="block space-y-1.5">
			<span class={label}>{t('servers.confirm.password')}</span>
			<input
				type="password"
				autocomplete="current-password"
				class={input}
				bind:value={password}
				aria-invalid={wrong}
			/>
			{#if wrong}<span class="text-xs text-danger">{t('servers.confirm.wrong')}</span>{/if}
		</label>
		{#if error && !wrong}<ErrorCallout {error} />{/if}
		<div class="flex justify-end gap-2">
			<button type="button" class={btn.ghost} onclick={() => (open = false)}>
				{t('common.cancel')}
			</button>
			<button class={danger ? btn.danger : btn.primary} disabled={busy || !password}>{cta}</button>
		</div>
	</form>
</Modal>
