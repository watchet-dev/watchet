<script lang="ts">
	// Ghost copy button; the icon turns into a success check for 1.5 s (DESIGN.md "Code block").
	import Check from '@lucide/svelte/icons/check';
	import Copy from '@lucide/svelte/icons/copy';
	import { t } from '#lib/i18n/index.svelte.js';
	import { btn } from './ui.js';

	type Props = { text: string; label?: string };
	let { text, label }: Props = $props();
	let done = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;

	async function handleCopy() {
		try {
			await navigator.clipboard.writeText(text);
			done = true;
			clearTimeout(timer);
			timer = setTimeout(() => (done = false), 1500);
		} catch {
			done = false;
		}
	}
</script>

<button
	type="button"
	class={btn(label ? 'secondary' : 'ghost', 'sm', label ? '' : 'w-7 px-0')}
	title={t('errors.copy')}
	aria-label={label ?? t('errors.copy')}
	onclick={handleCopy}
>
	{#if done}<Check class="size-3.5 text-success" />{:else}<Copy class="size-3.5" />{/if}
	{#if label}{done ? t('errors.copied') : label}{/if}
</button>
