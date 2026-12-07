<script lang="ts">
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
			setTimeout(() => (copied = false), 2000);
		} catch {
			copied = false;
		}
	}
</script>

<div class="flex items-start gap-2 rounded-lg border border-border-default bg-canvas p-3">
	<code class="flex-1 font-mono text-xs leading-5 break-all text-text-primary select-all">
		{value}
	</code>
	<button
		class="inline-flex size-7 shrink-0 items-center justify-center rounded-sm text-text-secondary hover:bg-fill-hover hover:text-text-primary"
		onclick={handleCopy}
		aria-label={t('servers.copy')}
		title={copied ? t('servers.copied') : t('servers.copy')}
	>
		{#if copied}<Check class="size-4 text-success" />{:else}<Copy class="size-4" />{/if}
	</button>
</div>
