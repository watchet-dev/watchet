<script lang="ts">
	// Hub admin pages: content only for admins; the hub enforces it anyway. The sidebar has one Admin
	// item, so the section's pages are reached through the link tabs on top.
	import type { LayoutProps } from './$types';
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import Shield from '@lucide/svelte/icons/shield';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import { tabClass } from '#lib/components/ui/tabs/index.js';

	let { children }: LayoutProps = $props();

	const sections = ['workspaces', 'users', 'alerts', 'audit', 'settings', 'system'];
	const current = (s: string) =>
		page.url.pathname === `/admin/${s}` || page.url.pathname.startsWith(`/admin/${s}/`);
</script>

{#if auth.isAdmin}
	<nav aria-label={t('admin.nav.label')} class="mb-6 flex items-end gap-6 border-b border-line">
		{#each sections as s (s)}
			<a href="/admin/{s}" class={tabClass} aria-current={current(s) ? 'page' : undefined}>
				{t(`admin.nav.${s}`)}
			</a>
		{/each}
	</nav>
	{@render children()}
{:else}
	<EmptyState icon={Shield} title={t('admin.only_title')} text={t('admin.only_text')} />
{/if}
