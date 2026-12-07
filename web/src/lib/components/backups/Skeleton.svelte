<script lang="ts">
	type Props = { rows?: number; stats?: boolean };
	let { rows = 4, stats = false }: Props = $props();
</script>

<div class="animate-pulse" aria-busy="true">
	{#if stats}
		<div class="mb-6 grid grid-cols-4 gap-4">
			{#each { length: 4 }, i (i)}
				<div class="h-[110px] rounded-xl border border-border-subtle bg-surface"></div>
			{/each}
		</div>
	{/if}
	<div class="rounded-xl border border-border-subtle bg-surface">
		<div class="h-11 border-b border-border-subtle"></div>
		{#each { length: rows }, i (i)}
			<div
				class="flex h-[52px] items-center gap-4 border-b border-border-subtle px-4 last:border-0"
			>
				<div class="h-3 w-32 rounded-sm bg-track"></div>
				<div class="h-3 flex-1 rounded-sm bg-track"></div>
				<div class="h-3 w-20 rounded-sm bg-track"></div>
			</div>
		{/each}
	</div>
</div>
