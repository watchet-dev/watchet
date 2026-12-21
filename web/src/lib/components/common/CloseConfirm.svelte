<script lang="ts">
	// "Close the form?" before a form with unsaved input closes (docs/design/app.md "Dialogs"). It is
	// rendered inside the form's dialog root, so it stacks above the form: Escape, a click outside and
	// "Keep editing" return to the form with its input; "Close" calls `onclose`.
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { open: boolean; onclose: () => void };
	let { open = $bindable(), onclose }: Props = $props();
</script>

<Dialog.Root bind:open>
	<Dialog.Content size="sm">
		<Dialog.Header>
			<Dialog.Title>{t('common.unsaved.title')}</Dialog.Title>
			<Dialog.Description>{t('common.unsaved.text')}</Dialog.Description>
		</Dialog.Header>
		<Dialog.Footer>
			<Button variant="ghost" onclick={() => (open = false)}>{t('common.unsaved.keep')}</Button>
			<Button variant="destructive" onclick={onclose}>{t('common.close')}</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
