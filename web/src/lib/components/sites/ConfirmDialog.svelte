<script lang="ts">
	// DESIGN.md "Dialogs": a 400px destructive confirmation that names the object.
	import { Dialog } from 'bits-ui';
	import { t } from '#lib/i18n/index.svelte.js';
	import { ApiError } from '#lib/api/http.js';
	import { errorText } from './errors.js';
	import { btn } from './ui.js';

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

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-50 bg-backdrop" />
		<Dialog.Content
			class="fixed top-1/2 left-1/2 z-50 w-[400px] -translate-x-1/2 -translate-y-1/2 rounded-xl border border-border-default bg-surface-raised p-5 shadow-2xl shadow-black/50"
		>
			<Dialog.Title class="text-[15px] font-semibold">{title}</Dialog.Title>
			<Dialog.Description class="mt-1.5 text-sm text-text-secondary">{text}</Dialog.Description>
			{#if error}<p class="mt-3 text-xs text-danger" role="alert">{error}</p>{/if}
			<div class="mt-5 flex justify-end gap-2">
				<Dialog.Close class={btn('ghost')}>{t('common.cancel')}</Dialog.Close>
				<button type="button" class={btn('danger')} disabled={busy} onclick={handleConfirm}>
					{confirmLabel}
				</button>
			</div>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
