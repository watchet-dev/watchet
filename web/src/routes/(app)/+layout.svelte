<script lang="ts">
	// Auth guard + AppShell (stage-0 spec, "UI"): loads /me, sends anonymous users to /login?next=,
	// and shows the "No access" card instead of a workspace page the caller is not a member of.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import type { LayoutProps } from './$types';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { prefs } from '#lib/stores/prefs.svelte.js';
	import Sidebar from '#lib/components/layout/Sidebar.svelte';
	import NoAccess from '#lib/components/layout/NoAccess.svelte';
	import { Toaster } from '#lib/components/ui/sonner/index.js';

	let { children }: LayoutProps = $props();

	$effect(() => {
		if (!auth.ready) void auth.load();
		else if (!auth.me)
			void goto(`/login?next=${encodeURIComponent(page.url.pathname + page.url.search)}`);
	});

	const slug = $derived(page.params.slug ?? null);
	const membership = $derived(
		slug ? (auth.me?.memberships.find((m) => m.workspace.slug === slug) ?? null) : null
	);
	// Outside a workspace (account, admin) the sidebar keeps the last used one.
	const navSlug = $derived(
		slug ??
			(auth.me?.memberships.some((m) => m.workspace.slug === prefs.lastWorkspace)
				? prefs.lastWorkspace
				: null)
	);

	$effect(() => {
		if (membership) prefs.setLastWorkspace(membership.workspace.slug);
	});
</script>

{#if auth.me}
	<a
		href="#main"
		class="sr-only rounded-sm bg-inverse px-3 py-2 text-on-inverse focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-50"
	>
		{t('shell.skip')}
	</a>
	<div class="grid min-h-screen grid-cols-[auto_minmax(0,1fr)]">
		<Sidebar slug={navSlug} />
		<main
			id="main"
			tabindex="-1"
			class="mx-auto w-full max-w-[1240px] px-10 pt-8 pb-28 outline-none"
		>
			{#if slug && !membership}
				{#key slug}<NoAccess {slug} />{/key}
			{:else}
				{#if membership?.workspace.status === 'suspended'}
					<div
						role="status"
						class="mb-6 flex items-center gap-3 rounded-lg border border-warning-edge bg-warning-tint px-4 py-3 text-sm"
					>
						<TriangleAlert size={16} class="shrink-0 text-warning" aria-hidden="true" />
						{t('shell.ws.suspended_banner')}
					</div>
				{/if}
				{@render children()}
			{/if}
		</main>
	</div>
	<Toaster />
{/if}
