<script lang="ts">
	import '#lib/styles/app.css';
	import { i18n } from '#lib/i18n/index.svelte.js';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();

	// The only writer of <html lang>: it holds for the language the browser gave at the start too, not only a chosen one.
	$effect(() => {
		document.documentElement.lang = i18n.lang;
	});
</script>

<svelte:head>
	<link rel="icon" type="image/png" href="/favicon.png" />
	<link rel="apple-touch-icon" href="/apple-touch-icon.png" />
</svelte:head>

{@render children()}
