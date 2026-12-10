<script lang="ts">
	import Callout from '#lib/components/common/Callout.svelte';
	// Auth guard + AppShell (stage-0 spec, "UI"): loads /me, sends anonymous users to /login?next=,
	// and shows the "No access" card instead of a workspace page the caller is not a member of.
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import type { LayoutProps } from './$types';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { prefs } from '#lib/stores/prefs.svelte.js';
	import Sidebar from '#lib/components/layout/Sidebar.svelte';
	import NoAccess from '#lib/components/layout/NoAccess.svelte';
	import { Toaster } from '#lib/components/ui/sonner/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import Menu from '@lucide/svelte/icons/menu';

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

	// Below 768 px the sidebar is a left drawer opened from the top bar (docs/design/app.md); a
	// navigation closes it.
	let menuOpen = $state(false);
	$effect(() => {
		void page.url.pathname;
		menuOpen = false;
	});
</script>

{#if auth.me}
	<a
		href="#main"
		class="sr-only rounded-sm bg-inverse px-3 py-2 text-on-inverse focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-50"
	>
		{t('shell.skip')}
	</a>
	<div class="min-h-screen md:grid md:grid-cols-[auto_minmax(0,1fr)]">
		<div class="hidden md:block"><Sidebar slug={navSlug} /></div>
		<header
			class="sticky top-0 z-30 flex h-14 items-center gap-2 border-b border-line bg-canvas px-4 md:hidden"
		>
			<Button
				variant="ghost"
				size="icon"
				aria-label={t('shell.menu')}
				aria-expanded={menuOpen}
				onclick={() => (menuOpen = true)}
			>
				<Menu size={18} />
			</Button>
			<a href="/" class="flex items-center gap-[9px] text-[17px] font-bold tracking-[-0.02em]">
				<i class="size-2.5 rounded-full bg-brand-green" aria-hidden="true"></i>watchet
			</a>
		</header>
		<Sheet.Root bind:open={menuOpen}>
			<Sheet.Content side="left" class="data-[side=left]:w-72" showCloseButton={false}>
				<Sheet.Title class="sr-only">{t('shell.nav')}</Sheet.Title>
				<Sidebar slug={navSlug} drawer />
			</Sheet.Content>
		</Sheet.Root>
		<main
			id="main"
			tabindex="-1"
			class="mx-auto w-full max-w-[1240px] px-4 pt-5 pb-28 outline-none md:px-10 md:pt-8"
		>
			{#if slug && !membership}
				{#key slug}<NoAccess {slug} />{/key}
			{:else}
				{#if membership?.workspace.status === 'suspended'}
					<Callout tone="warning" class="mb-6">{t('shell.ws.suspended_banner')}</Callout>
				{/if}
				{@render children()}
			{/if}
		</main>
	</div>
	<Toaster />
{/if}
