<script lang="ts">
	// The backups page while it loads: optional stat tiles, then table rows.
	import CommonSkeleton from '#lib/components/common/Skeleton.svelte';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';

	type Props = { rows?: number; stats?: boolean };
	let { rows = 4, stats = false }: Props = $props();
</script>

{#if stats}
	<div class="mb-6 grid grid-cols-4 gap-4">
		{#each { length: 4 }, i (i)}<Skeleton class="h-[6.875rem] rounded-xl" />{/each}
	</div>
{/if}
<CommonSkeleton {rows} height={52} />
