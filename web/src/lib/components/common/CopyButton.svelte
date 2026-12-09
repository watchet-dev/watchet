<script lang="ts">
	// Ghost copy button (DESIGN.md "Code block"): after copying, the icon becomes a success check
	// for 1.5 s. With `label` it is an outline button with text.
	import Check from '@lucide/svelte/icons/check';
	import Copy from '@lucide/svelte/icons/copy';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { copyText } from '#lib/utils/clipboard.js';

	type Props = { text: string; label?: string; class?: string };
	let { text, label, class: cls }: Props = $props();

	let done = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;
	$effect(() => () => clearTimeout(timer));

	async function handleCopy() {
		try {
			await copyText(text);
			done = true;
			clearTimeout(timer);
			timer = setTimeout(() => (done = false), 1500);
		} catch {
			done = false;
		}
	}
</script>

<Button
	variant={label ? 'outline' : 'ghost'}
	size={label ? 'sm' : 'icon-sm'}
	class={cls}
	title={done ? t('common.copied') : t('common.copy')}
	aria-label={label ?? t('common.copy')}
	onclick={handleCopy}
>
	{#if done}<Check class="text-success" aria-hidden="true" />{:else}<Copy aria-hidden="true" />{/if}
	{#if label}{done ? t('common.copied') : label}{/if}
</Button>
