<script lang="ts">
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import type { ApiError } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorText } from './format.js';
	import { btn } from './ui.js';

	type Props = { error: ApiError; onRetry: () => void };
	let { error, onRetry }: Props = $props();
</script>

<div
	class="flex items-center gap-3 rounded-lg border border-danger-edge bg-danger-tint px-4 py-3 text-sm"
	role="alert"
>
	<CircleAlert class="size-4 shrink-0 text-danger" />
	<span class="flex-1 text-text-primary">{errorText(error)}</span>
	<button type="button" class="{btn.secondary} {btn.sm}" onclick={onRetry}>
		{t('common.retry')}
	</button>
</div>
