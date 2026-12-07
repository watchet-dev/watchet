<script lang="ts">
	import type { SourceDetails } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { badge } from './ui.js';

	type Props = { source: SourceDetails };
	let { source }: Props = $props();
</script>

<div
	class="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 font-mono text-xs text-text-tertiary"
>
	<span>{t(`backups.type.${source.type}`)}</span>
	{#if source.docker}<span class="{badge.base} {badge.neutral} font-sans">Docker</span>{/if}
	{#if !source.present}
		<span class="{badge.base} {badge.warning} font-sans">{t('backups.removed')}</span>
	{/if}
</div>
{#if source.error}
	<div class="mt-1 max-w-[360px] truncate text-xs text-danger" title={source.error}>
		{source.error}
	</div>
{/if}
