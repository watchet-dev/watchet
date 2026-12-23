<script lang="ts">
	// DESIGN.md "Code block": sunken canvas, subtle border, 8 px radius, mono; a ghost Copy button
	// top right. Long lines scroll sideways, commands never wrap.
	import { cn } from '#lib/utils.js';
	import CopyButton from './CopyButton.svelte';

	type Props = { code: string; class?: string };
	let { code, class: cls }: Props = $props();
</script>

<div class={cn('relative rounded-lg border border-border-subtle bg-canvas', cls)}>
	<pre
		class="overflow-x-auto py-2.5 pr-11 pl-3 font-mono text-[0.8125rem] leading-5 text-text-primary">{code}</pre>
	<CopyButton text={code} class="absolute top-1 right-1 bg-canvas" />
</div>
