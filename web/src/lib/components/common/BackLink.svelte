<script lang="ts">
	// The back arrow before the title of a page that sits under another one. It goes back in the
	// browser history when the user came from another page of the app; opened directly (a shared
	// link, a reload), it leads to `href`, the parent page.
	import ArrowLeft from '@lucide/svelte/icons/arrow-left';
	import { afterNavigate } from '$app/navigation';
	import { t } from '#lib/i18n/index.svelte.js';

	type Props = { href: string };
	let { href }: Props = $props();

	let cameFromApp = $state(false);
	afterNavigate(({ from }) => {
		if (from) cameFromApp = true;
	});

	function handleClick(e: MouseEvent) {
		if (!cameFromApp || e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
		e.preventDefault();
		history.back();
	}
</script>

<a
	{href}
	onclick={handleClick}
	aria-label={t('common.back')}
	title={t('common.back')}
	class="-ml-1.5 inline-flex size-8 shrink-0 items-center justify-center rounded-md text-text-tertiary transition-colors duration-100 hover:bg-fill-hover hover:text-text-primary"
>
	<ArrowLeft class="size-5" aria-hidden="true" />
</a>
