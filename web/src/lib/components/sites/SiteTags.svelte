<script lang="ts">
	// A site's tags as small mono chips (the sites list and the site page header).
	type Props = { tags: string[]; class?: string };
	let { tags, class: cls }: Props = $props();
</script>

{#if tags.length}
	<span class={['inline-flex min-w-0 flex-wrap gap-1', cls]}>
		{#each tags as tag (tag)}
			<span
				class="rounded-sm bg-fill-hover px-1.5 font-mono text-[0.6875rem] leading-4 text-text-secondary"
			>
				{tag}
			</span>
		{/each}
	</span>
{/if}
