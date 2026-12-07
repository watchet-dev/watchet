<script lang="ts">
	// Re-enter the account password for a confirmed action (stage-0 "Confirm tokens").
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorText } from './format.js';
	import { btn, input, label } from './ui.js';

	type Props = {
		submitLabel: string;
		danger?: boolean;
		onSubmit: (password: string) => Promise<void>;
		onCancel: () => void;
	};
	let { submitLabel, danger = false, onSubmit, onCancel }: Props = $props();

	let password = $state('');
	let busy = $state(false);
	let error = $state('');

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!password) return;
		busy = true;
		error = '';
		try {
			await onSubmit(password);
		} catch (err) {
			error = errorText(err);
		} finally {
			busy = false;
			password = '';
		}
	}
</script>

<form onsubmit={handleSubmit}>
	<label class="block">
		<span class={label}>{t('backups.password')}</span>
		<input
			type="password"
			class={input}
			autocomplete="current-password"
			bind:value={password}
			aria-invalid={!!error}
		/>
	</label>
	{#if error}<p class="mt-1.5 text-xs text-danger" role="alert">{error}</p>{/if}
	<div class="mt-5 flex justify-end gap-2">
		<button type="button" class={btn.ghost} onclick={onCancel}>{t('common.cancel')}</button>
		<button type="submit" class={danger ? btn.danger : btn.primary} disabled={busy || !password}>
			{submitLabel}
		</button>
	</div>
</form>
