<script lang="ts">
	// Re-enter the account password for a confirmed action (stage-0 "Confirm tokens").
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import PasswordField from '#lib/components/common/PasswordField.svelte';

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
			error = errorMessage(err, 'backups');
		} finally {
			busy = false;
			password = '';
		}
	}
</script>

<form onsubmit={handleSubmit}>
	<PasswordField id="backups-password" bind:value={password} error={error || undefined} />
	<div class="mt-5 flex justify-end gap-2">
		<Button variant="ghost" onclick={onCancel}>{t('common.cancel')}</Button>
		<Button
			variant={danger ? 'destructive' : 'default'}
			type="submit"
			loading={busy}
			disabled={!password}
		>
			{submitLabel}
		</Button>
	</div>
</form>
