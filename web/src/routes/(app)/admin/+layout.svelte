<script lang="ts">
	// Hub admin pages: content only for admins; the hub enforces it anyway. The sidebar has one Admin
	// item, so the section's pages are reached through the link tabs on top. Backup storage shows how
	// many storage changes wait for approval (S14-UI-1).
	import type { LayoutProps } from './$types';
	import { page } from '$app/state';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import Shield from '@lucide/svelte/icons/shield';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import { pendingTargets } from '#lib/components/admin/pendingTargets.svelte.js';
	import { awaitingApproval } from '#lib/components/backups/targets.js';
	import { tabClass } from '#lib/components/ui/tabs/index.js';
	import { formatNumber } from '#lib/utils/format.js';

	let { children }: LayoutProps = $props();

	const sections = ['workspaces', 'users', 'alerts', 'backups', 'audit', 'settings', 'system'];
	const current = (s: string) =>
		page.url.pathname === `/admin/${s}` || page.url.pathname.startsWith(`/admin/${s}/`);

	$effect(() => {
		if (auth.isAdmin) return pendingTargets.start();
	});
	const waiting = $derived(awaitingApproval(pendingTargets.data));
</script>

{#if auth.isAdmin}
	<nav
		aria-label={t('admin.nav.label')}
		class="mb-6 flex flex-wrap items-end gap-x-6 border-b border-line"
	>
		{#each sections as s (s)}
			<a href="/admin/{s}" class={tabClass} aria-current={current(s) ? 'page' : undefined}>
				{t(`admin.nav.${s}`)}
				{#if s === 'backups' && waiting > 0}
					<span
						class="rounded-full bg-warning-tint px-1.5 font-mono text-[0.6875rem] text-warning"
						title={tn('admin.storage.waiting', waiting)}
						aria-hidden="true"
					>
						{formatNumber(waiting)}
					</span>
					<span class="sr-only">{tn('admin.storage.waiting', waiting)}</span>
				{/if}
			</a>
		{/each}
	</nav>
	{@render children()}
{:else}
	<EmptyState icon={Shield} title={t('admin.only_title')} text={t('admin.only_text')} />
{/if}
