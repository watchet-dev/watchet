<script lang="ts">
	// The back arrow before the title of a page that sits under another one; it leads to that
	// parent page, not to the browser history, so it works the same after opening a shared link.
	import ArrowLeft from '@lucide/svelte/icons/arrow-left';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { href: string };
	let { href }: Props = $props();
</script>

<a
	{href}
	aria-label={t('common.back')}
	title={t('common.back')}
	class="-ml-1.5 inline-flex size-8 shrink-0 items-center justify-center rounded-md text-text-tertiary transition-colors duration-100 hover:bg-fill-hover hover:text-text-primary"
>
	<ArrowLeft class="size-5" aria-hidden="true" />
</a>
