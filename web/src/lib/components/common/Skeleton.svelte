<script lang="ts">
	// Loading placeholder rows (docs/design/app.md "Loading"), shown only after 100 ms so fast
	// answers do not flash.
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { rows?: number; height?: number; label?: string };
	let { rows = 3, height = 40, label }: Props = $props();
</script>

<div role="status" aria-busy="true" aria-label={label ?? t('common.loading')} class="grid gap-2">
	{#each { length: rows }, i (i)}
		<Skeleton class="rounded-lg" style="height: {height}px; opacity: {1 - i * (0.6 / rows)}" />
	{/each}
</div>
