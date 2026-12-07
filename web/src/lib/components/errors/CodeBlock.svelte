<script lang="ts">
	// Code block (DESIGN.md "Surfaces"): sunken, monospace, copy at top right, scrolls sideways.
	import CopyButton from './CopyButton.svelte';

	type Props = { code: string };
	let { code }: Props = $props();
</script>

<div class="relative rounded-lg border border-border-subtle bg-canvas">
	<pre class="overflow-x-auto py-2.5 pr-12 pl-3 font-mono text-xs leading-5">{code}</pre>
	<div class="absolute top-1 right-1"><CopyButton text={code} /></div>
</div>
