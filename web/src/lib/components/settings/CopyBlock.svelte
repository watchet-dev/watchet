<script lang="ts">
	// Code block with a Copy button; the icon turns into a check for 1.5 s after copying.
	import Copy from '@lucide/svelte/icons/copy';
	import Check from '@lucide/svelte/icons/check';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { value: string };
	let { value }: Props = $props();

	let copied = $state(false);
	async function handleCopy() {
		try {
			await navigator.clipboard.writeText(value);
			copied = true;
			setTimeout(() => (copied = false), 1500);
		} catch {
			copied = false;
		}
	}
</script>

<div
	class="flex items-center gap-2 rounded-lg border border-border-subtle bg-canvas py-1.5 pr-1.5 pl-3"
>
	<code class="min-w-0 flex-1 overflow-x-auto font-mono text-[13px] whitespace-nowrap">
		{value}
	</code>
	<button
		type="button"
		aria-label={t('settings.copy')}
		title={t('settings.copy')}
		class="flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-md text-text-tertiary hover:bg-fill-hover hover:text-text-primary"
		onclick={handleCopy}
	>
		{#if copied}<Check class="size-4 text-success" />{:else}<Copy class="size-4" />{/if}
	</button>
</div>
