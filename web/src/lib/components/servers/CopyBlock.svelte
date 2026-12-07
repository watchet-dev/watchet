<script lang="ts">
	// A one-line command with a Copy button; the icon turns into a check for 2 s after copying.
	import Copy from '@lucide/svelte/icons/copy';
	import Check from '@lucide/svelte/icons/check';
	import { Button } from '#lib/components/ui/button/index.js';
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
	<Button
		variant="ghost"
		size="icon-sm"
		onclick={handleCopy}
		aria-label={t('servers.copy')}
		title={copied ? t('servers.copied') : t('servers.copy')}
	>
		{#if copied}<Check class="text-success" />{:else}<Copy />{/if}
	</Button>
</div>
