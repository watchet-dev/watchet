<script lang="ts">
	// Guard + AppShell. Placeholder until the shell lands: loads /me, sends anonymous users to /login.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import type { LayoutProps } from './$types';
	import { auth } from '#lib/stores/auth.svelte.js';

	let { children }: LayoutProps = $props();

	$effect(() => {
		if (!auth.ready) void auth.load();
		else if (!auth.me)
			void goto(`/login?next=${encodeURIComponent(page.url.pathname + page.url.search)}`);
	});
</script>

{#if auth.me}
	<main class="p-8">{@render children()}</main>
{/if}
