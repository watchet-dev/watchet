<script lang="ts">
	// Skeleton rows that appear only after 300 ms (docs/design/app.md, "Loading").
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { rows?: number; height?: string };
	let { rows = 4, height = 'h-11' }: Props = $props();

	let visible = $state(false);
	$effect(() => {
		const id = setTimeout(() => (visible = true), 300);
		return () => clearTimeout(id);
	});
</script>

<div class="flex flex-col gap-2" aria-busy="true">
	{#if visible}
		{#each { length: rows }, i (i)}
			<div class="{height} animate-pulse rounded-sm bg-fill-hover motion-reduce:animate-none"></div>
		{/each}
	{/if}
	<span class="sr-only">{t('common.loading')}</span>
</div>
