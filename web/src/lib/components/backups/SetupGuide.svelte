<script lang="ts">
	// The per-server empty state of §8: the setup command, what it does, the manual fallback.
	import { t } from '#lib/i18n/index.svelte.js';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';

	const DOCS =
		'https://github.com/watchet-dev/watchet/blob/main/docs/backups.md#discover-and-configure-sources';
	const steps = ['discover', 'user', 'secrets', 'password', 'test'];
</script>

<div class="max-w-[40rem]">
	<p class="mb-2 text-sm text-text-secondary">{t('backups.setup.run')}</p>
	<CodeBlock code="sudo watchet-agent backup setup" />
	<ul class="mt-3 list-disc space-y-0.5 pl-5 text-[0.8125rem] text-text-secondary">
		{#each steps as s (s)}<li>{t(`backups.setup.step.${s}`)}</li>{/each}
	</ul>
	<p class="mt-3 text-[0.8125rem] text-text-secondary">{t('backups.setup.restic')}</p>
	<p class="mt-3 text-[0.8125rem] text-text-tertiary">
		{t('backups.setup.manual')}
		<a class="text-link hover:underline" href={DOCS} target="_blank" rel="noopener noreferrer">
			{t('backups.setup.manual_link')}
		</a>
	</p>
</div>
