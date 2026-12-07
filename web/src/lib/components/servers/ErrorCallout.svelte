<script lang="ts">
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import { ApiError } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { btn } from './ui.js';
	type Props = { error: unknown; onretry?: () => void };
	let { error, onretry }: Props = $props();
	const msg = $derived(errorText(error));

	function errorText(e: unknown) {
		if (!(e instanceof ApiError)) return t('common.error.internal');
		if (e.isNetwork) return t('common.error.network');
		if (e.status === 429) return t('common.error.rate_limited', { s: e.retryAfter || 1 });
		if (e.status === 403) return t('common.error.forbidden');
		if (e.status === 404) return t('common.error.not_found');
		if (e.status >= 500) return t('common.error.internal');
		return e.message;
	}
</script>

<div
	role="alert"
	class="flex items-center gap-3 rounded-lg border border-danger-edge bg-danger-tint px-4 py-3 text-[13px]"
>
	<CircleAlert class="size-4 shrink-0 text-danger" />
	<span class="flex-1 text-text-primary">{msg}</span>
	{#if onretry}
		<button class={btn.secondary} onclick={onretry}>{t('common.retry')}</button>
	{/if}
</div>
