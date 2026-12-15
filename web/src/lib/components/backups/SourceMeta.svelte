<script lang="ts">
	import type { SourceDetails } from '#lib/api/types/backups.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Badge } from '#lib/components/ui/badge/index.js';

	/** labelled: the job shows its own label, so the source name moves here. */
	type Props = { source: SourceDetails; labelled?: boolean };
	let { source, labelled = false }: Props = $props();
</script>

<div
	class="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 font-mono text-xs text-text-tertiary"
>
	{#if labelled}<span class="text-text-secondary">{source.name}</span>{/if}
	<span>{t(`backups.type.${source.type}`)}</span>
	{#if source.docker}
		<Badge variant="neutral" class="font-sans">Docker</Badge>
		<span title={t('backups.source.container')}>{source.docker}</span>
	{/if}
	{#if !source.present}
		<Badge variant="warning" class="font-sans">{t('backups.removed')}</Badge>
	{/if}
</div>
{#if source.error}
	<div class="mt-1 max-w-[22.5rem] truncate text-xs text-danger" title={source.error}>
		{source.error}
	</div>
{/if}
