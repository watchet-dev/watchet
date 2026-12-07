<script lang="ts">
	// DESIGN.md "Error": an inline callout in the failed area with a Retry button.
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import type { ApiError } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorText } from './errors.js';
	import { btn } from './ui.js';

	type Props = { error: ApiError | string; onretry?: () => void; ondismiss?: () => void };
	let { error, onretry, ondismiss }: Props = $props();
	const text = $derived(typeof error === 'string' ? error : errorText(error));
</script>

<div
	class="flex items-center gap-3 rounded-lg border border-danger-edge bg-danger-tint px-4 py-3 text-sm"
	role="alert"
>
	<CircleAlert class="size-4 shrink-0 text-danger" />
	<span class="flex-1">{text}</span>
	{#if onretry}
		<button type="button" class={btn('secondary', 'sm')} onclick={onretry}>
			{t('common.retry')}
		</button>
	{/if}
	{#if ondismiss}
		<button type="button" class={btn('ghost', 'sm')} onclick={ondismiss}>
			{t('sites.dismiss')}
		</button>
	{/if}
</div>
