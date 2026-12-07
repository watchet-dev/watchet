<script lang="ts">
	// Destructive confirmation naming the object (app.md "Dialogs").
	import { t } from '#lib/i18n/index.svelte.js';
	import Button from '../overview/Button.svelte';
	import ErrorCallout from '../overview/ErrorCallout.svelte';
	import Dialog from './Dialog.svelte';

	type Props = { open: boolean; title: string; text: string; ondelete: () => Promise<unknown> };
	let { open = $bindable(), title, text, ondelete }: Props = $props();

	let pending = $state(false);
	let error = $state<unknown>(null);

	async function handleDelete() {
		pending = true;
		error = null;
		try {
			await ondelete();
			open = false;
		} catch (e) {
			error = e;
		} finally {
			pending = false;
		}
	}
</script>

<Dialog bind:open {title} description={text} size="sm">
	{#if error}<ErrorCallout {error} />{/if}
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (open = false)}>{t('common.cancel')}</Button>
		<Button variant="danger" {pending} onclick={handleDelete}>{t('common.delete')}</Button>
	{/snippet}
</Dialog>
