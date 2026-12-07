<script lang="ts">
	// Error alert with Retry (stage-0 spec, "Common rules"). The message comes from errorMessage().
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from './errors.js';
	import { btn } from './styles.js';

	type Props = { error: unknown; onretry?: () => void; compact?: boolean };
	let { error, onretry, compact = false }: Props = $props();
</script>

<div
	role="alert"
	class={[
		'flex items-start gap-3 rounded-lg border border-danger-edge bg-danger-tint text-sm',
		compact ? 'px-3 py-2' : 'px-4 py-3'
	]}
>
	<CircleAlert size={16} class="mt-[3px] shrink-0 text-danger" aria-hidden="true" />
	<div class="min-w-0 flex-1">
		<p>{errorMessage(error)}</p>
	</div>
	{#if onretry}
		<button type="button" class={btn('secondary', 'sm')} onclick={onretry}>
			{t('common.retry')}
		</button>
	{/if}
</div>
