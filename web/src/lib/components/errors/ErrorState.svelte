<script lang="ts">
	// A failed load: what happened and a Retry button (DESIGN.md "Voice").
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errText } from './format.js';
	import { btn } from './ui.js';

	type Props = { error: unknown; onretry: () => void };
	let { error, onretry }: Props = $props();
</script>

<div
	role="alert"
	class="flex items-center gap-3 rounded-lg border border-danger-edge bg-danger-tint px-4 py-3 text-sm"
>
	<CircleAlert class="size-4 shrink-0 text-danger" />
	<span class="min-w-0 flex-1 text-text-primary">{errText(error)}</span>
	<button type="button" class={btn('secondary', 'sm')} onclick={onretry}>
		{t('common.retry')}
	</button>
</div>
