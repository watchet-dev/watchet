<script lang="ts">
	import type { Snippet } from 'svelte';
	type Props = {
		tone: 'success' | 'warning' | 'danger' | 'info' | 'neutral';
		title?: string;
		children: Snippet;
	};
	let { tone, title, children }: Props = $props();
	const cls = {
		success: 'bg-success-tint border-success-edge text-success',
		warning: 'bg-warning-tint border-warning-edge text-warning',
		danger: 'bg-danger-tint border-danger-edge text-danger',
		info: 'bg-info-tint border-info-edge text-info',
		neutral: 'bg-neutral-tint border-neutral-edge text-text-secondary'
	};
</script>

<span
	{title}
	class="inline-flex h-5 items-center rounded-full border px-2 text-xs font-medium whitespace-nowrap {cls[
		tone
	]}"
>
	{@render children()}
</span>
