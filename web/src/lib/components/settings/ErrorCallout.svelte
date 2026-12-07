<script lang="ts">
	// Failed load of one area: message and Retry; the rest of the page keeps working.
	import Button from './Button.svelte';
	import Callout from './Callout.svelte';
	import { errorText } from './errors.js';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { error: unknown; onretry: () => void };
	let { error, onretry }: Props = $props();
</script>

<Callout tone="danger">
	{errorText(error)}
	{#snippet action()}
		<Button size="sm" onclick={onretry}>{t('common.retry')}</Button>
	{/snippet}
</Callout>
