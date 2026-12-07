<script lang="ts">
	// A key=value tag (event tags, labels): mono, the key muted, the value truncated.
	type Props = { name: string; value: string };
	let { name, value }: Props = $props();
</script>

<span
	class="inline-flex h-6 items-center overflow-hidden rounded-sm border border-border-default font-mono text-xs"
>
	<span class="border-r border-border-default px-1.5 text-text-tertiary">{name}</span>
	<span class="max-w-60 truncate px-1.5">{value}</span>
</span>
