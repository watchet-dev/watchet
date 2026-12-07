<script lang="ts">
	import Copy from '@lucide/svelte/icons/copy';
	import Check from '@lucide/svelte/icons/check';
	import { t } from '#lib/i18n/index.svelte.js';
	import { btn } from './ui.js';

	type Props = { code: string };
	let { code }: Props = $props();

	let copied = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;

	async function handleCopy() {
		try {
			await navigator.clipboard.writeText(code);
			copied = true;
			clearTimeout(timer);
			timer = setTimeout(() => (copied = false), 1500);
		} catch {
			copied = false;
		}
	}

	$effect(() => () => clearTimeout(timer));
</script>

<div class="relative rounded-lg border border-border-subtle bg-canvas">
	<pre
		class="overflow-x-auto py-2.5 pr-11 pl-3 font-mono text-[13px] leading-5 text-text-primary">{code}</pre>
	<button
		type="button"
		class="{btn.ghost} {btn.icon} absolute top-1.5 right-1.5"
		aria-label={t('backups.copy')}
		title={t('backups.copy')}
		onclick={handleCopy}
	>
		{#if copied}<Check class="size-4 text-success" />{:else}<Copy class="size-4" />{/if}
	</button>
</div>
