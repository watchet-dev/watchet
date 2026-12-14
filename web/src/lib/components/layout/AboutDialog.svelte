<script lang="ts">
	// "About": the notices AGPL-3.0 asks of an interactive interface (section 0, "Appropriate
	// Legal Notices"): the copyright, no warranty, the license and where the source is.
	import { Button } from '#lib/components/ui/button/index.js';
	import Modal from '#lib/components/common/Modal.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { LICENSE_URL, SOURCE_URL } from './source.js';

	type Props = { open: boolean };
	let { open = $bindable() }: Props = $props();
</script>

<Modal bind:open title={t('shell.about')} size="sm">
	<div class="flex flex-col gap-3 text-[0.8125rem] text-text-secondary">
		<p>{t('shell.about.copyright')}</p>
		<p>{t('shell.about.license')}</p>
		<p>{t('shell.about.warranty')}</p>
		<p class="flex flex-wrap gap-x-4 gap-y-1">
			<a
				class="text-link hover:underline"
				href={LICENSE_URL}
				target="_blank"
				rel="noopener noreferrer"
			>
				{t('shell.about.license_link')}
			</a>
			<a
				class="text-link hover:underline"
				href={SOURCE_URL}
				target="_blank"
				rel="noopener noreferrer"
			>
				{t('shell.about.source_link')}
			</a>
		</p>
	</div>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (open = false)}>{t('common.close')}</Button>
	{/snippet}
</Modal>
