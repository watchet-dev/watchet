<script lang="ts">
	// A small (i) next to a title that explains it on hover or focus.
	import Info from '@lucide/svelte/icons/info';
	import { t } from '#lib/i18n/index.svelte.js';
	import Tip from './Tip.svelte';

	type Props = { text: string };
	let { text }: Props = $props();
</script>

<Tip
	content={text}
	class="inline-flex cursor-help rounded-full text-text-muted hover:text-text-secondary"
>
	<Info class="size-3.5" aria-hidden="true" />
	<span class="sr-only">{t('common.info')}</span>
</Tip>
