<script lang="ts">
	type Props = { tone: 'success' | 'warning' | 'danger' | 'neutral'; pulse?: boolean };
	let { tone, pulse = false }: Props = $props();
	const bg = {
		success: 'bg-success',
		warning: 'bg-warning',
		danger: 'bg-danger',
		neutral: 'bg-neutral'
	};
</script>

<span class="relative inline-flex size-2 shrink-0">
	{#if pulse}
		<span
			class="absolute inset-0 animate-ping rounded-full opacity-60 motion-reduce:hidden {bg[tone]}"
		></span>
	{/if}
	<span class="relative size-2 rounded-full {bg[tone]}"></span>
</span>
