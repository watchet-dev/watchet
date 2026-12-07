<script lang="ts">
	// DESIGN.md "Dialogs": a destructive confirmation that names the object; stays open and shows
	// the error when the action fails.
	import * as AlertDialog from '#lib/components/ui/alert-dialog/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { ApiError } from '#lib/api/http.js';
	import { errorText } from './errors.js';

	type Props = {
		open: boolean;
		title: string;
		text: string;
		confirmLabel: string;
		onconfirm: () => Promise<void>;
	};
	let { open = $bindable(), title, text, confirmLabel, onconfirm }: Props = $props();
	let busy = $state(false);
	let error = $state('');

	async function handleConfirm() {
		busy = true;
		error = '';
		try {
			await onconfirm();
			open = false;
		} catch (e) {
			error = e instanceof ApiError ? errorText(e) : String(e);
		} finally {
			busy = false;
		}
	}
</script>

<AlertDialog.Root bind:open>
	<AlertDialog.Content>
		<AlertDialog.Header>
			<AlertDialog.Title>{title}</AlertDialog.Title>
			<AlertDialog.Description>{text}</AlertDialog.Description>
		</AlertDialog.Header>
		{#if error}<p class="text-xs text-danger" role="alert">{error}</p>{/if}
		<AlertDialog.Footer>
			<AlertDialog.Cancel>{t('common.cancel')}</AlertDialog.Cancel>
			<AlertDialog.Action variant="destructive" disabled={busy} onclick={handleConfirm}>
				{confirmLabel}
			</AlertDialog.Action>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
