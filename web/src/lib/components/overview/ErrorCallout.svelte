<script lang="ts">
	// DESIGN.md "Error": inline callout in the failed area with a Retry button.
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import Button from './Button.svelte';
	import { errorText } from './format.js';

	type Props = { error: unknown; onretry?: () => void; class?: string };
	let { error, onretry, class: klass }: Props = $props();
</script>

<div
	role="alert"
	class={cn(
		'flex items-center gap-3 rounded-lg border border-danger-edge bg-danger-tint px-4 py-3 text-[13px] leading-5',
		klass
	)}
>
	<CircleAlert class="size-4 shrink-0 text-danger" />
	<span class="flex-1 text-text-primary">{errorText(error)}</span>
	{#if onretry}
		<Button size="sm" onclick={onretry}>{t('common.retry')}</Button>
	{/if}
</div>
