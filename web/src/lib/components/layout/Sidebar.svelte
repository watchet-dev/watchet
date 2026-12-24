<script lang="ts">
	import { Button } from '#lib/components/ui/button/index.js';
	// Left sidebar: wordmark, workspace block, nav, then hub status, language
	// and the user menu at the bottom. Collapses to icons.
	import { page } from '$app/state';
	import PanelLeftClose from '@lucide/svelte/icons/panel-left-close';
	import PanelLeftOpen from '@lucide/svelte/icons/panel-left-open';
	import { nav } from '#lib/nav.js';
	import { t, tn } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { connection } from '#lib/stores/connection.svelte.js';
	import { prefs } from '#lib/stores/prefs.svelte.js';
	import { status } from '#lib/stores/status.svelte.js';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import { tones } from '#lib/components/common/styles.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { compactCount } from './badges.js';
	import { isActive, shownNav } from './nav-items.js';
	import LangSwitch from './LangSwitch.svelte';
	import UserMenu from './UserMenu.svelte';
	import WorkspaceSwitcher from './WorkspaceSwitcher.svelte';
	import { LICENSE_URL, SOURCE_URL } from './source.js';
	import Wordmark from './Wordmark.svelte';

	// `drawer`: rendered inside the mobile drawer, always expanded and without the collapse button.
	type Props = { slug: string | null; drawer?: boolean };
	let { slug, drawer = false }: Props = $props();

	const collapsed = $derived(!drawer && prefs.sidebarCollapsed);
	let langError = $state('');
	$effect(() => {
		if (!langError) return;
		const id = setTimeout(() => (langError = ''), 6000);
		return () => clearTimeout(id);
	});
	const items = $derived(
		shownNav(nav, { slug, role: slug ? auth.role(slug) : null, isAdmin: auth.isAdmin })
	);
	$effect(() => {
		if (slug) return status.watch(slug);
	});
	// The secondary items (notifications, settings, admin) stand apart with a gap.
	const SECONDARY = 80;
	const conn = $derived(
		{
			ok: { tone: 'ok', key: 'shell.conn.ok' },
			retrying: { tone: 'warning', key: 'shell.conn.retrying' },
			offline: { tone: 'neutral', key: 'shell.conn.offline' }
		}[connection.state] as { tone: 'ok' | 'warning' | 'neutral'; key: string }
	);
</script>

<aside
	class={[
		'flex flex-col gap-0.5 overflow-y-auto bg-canvas px-3 py-[1.125rem]',
		drawer ? 'h-full w-full' : 'sticky top-0 h-screen border-r border-line',
		!drawer && (collapsed ? 'w-16' : 'w-60')
	]}
	aria-label={t('shell.sidebar')}
>
	<div
		class={['flex items-center pb-[1.125rem]', collapsed ? 'flex-col gap-3' : 'gap-2 pr-0 pl-2.5']}
	>
		<a href="/" class="flex items-center">
			<Wordmark class="text-[1.0625rem]" compact={collapsed} />
		</a>
		{#if !drawer}<Button
				variant="ghost"
				size={collapsed ? 'icon' : 'icon-sm'}
				class={collapsed ? undefined : 'ml-auto'}
				aria-label={collapsed ? t('shell.expand') : t('shell.collapse')}
				title={collapsed ? t('shell.expand') : t('shell.collapse')}
				aria-expanded={!collapsed}
				onclick={() => prefs.toggleSidebar()}
			>
				{#if collapsed}<PanelLeftOpen class="size-4" />{:else}<PanelLeftClose class="size-4" />{/if}
			</Button>{/if}
	</div>

	<WorkspaceSwitcher {slug} {collapsed} />

	<nav aria-label={t('shell.nav')} class="flex flex-col gap-0.5 pb-4">
		{#each items as it, i (it.id)}
			{@const on = isActive(page.url.pathname, it)}
			{#if i > 0 && it.order >= SECONDARY && items[i - 1].order < SECONDARY}
				<div class="h-4" aria-hidden="true"></div>
			{/if}
			{@const badge = status.badges[it.id]}
			<a
				href={it.to}
				aria-current={on ? 'page' : undefined}
				title={collapsed ? t(it.labelKey) : undefined}
				class={[
					'group relative flex h-[2.375rem] items-center gap-[0.6875rem] rounded-lg px-2.5 font-medium transition-colors',
					collapsed && 'justify-center px-0',
					on
						? 'bg-surface-selected text-text-primary'
						: 'text-text-tertiary hover:bg-fill-hover hover:text-text-primary'
				]}
			>
				<it.icon class={['size-4.25', on && 'text-brand-blue']} aria-hidden="true" />
				{#if !collapsed}{t(it.labelKey)}{:else}<span class="sr-only">{t(it.labelKey)}</span>{/if}
				{#if badge}
					<span class="sr-only">, {tn('shell.badge', badge.count)}</span>
					{#if collapsed}
						<span
							class="absolute top-1.5 right-2 size-1.5 rounded-full {tones[badge.tone].fill}"
							aria-hidden="true"
						></span>
					{:else}
						<span
							class="ml-auto rounded-full px-1.5 text-[0.6875rem] leading-[1.125rem] font-semibold tabular-nums {tones[
								badge.tone
							].tint} {tones[badge.tone].text}"
							aria-hidden="true"
						>
							{compactCount(badge.count)}
						</span>
					{/if}
				{/if}
			</a>
		{/each}
	</nav>

	<div
		class="mt-auto grid gap-2.5 border-t border-line px-1 pt-3.5 pb-1 text-xs text-text-muted"
		class:justify-items-center={collapsed}
	>
		<div class="flex items-center justify-between gap-2 px-1">
			<div class="flex min-w-0 items-center gap-2 pl-1" role="status" title={t(conn.key)}>
				<StatusDot tone={conn.tone} />
				{#if !collapsed}<span class="truncate">{t(conn.key)}</span>{:else}<span class="sr-only">
						{t(conn.key)}
					</span>{/if}
			</div>
			{#if !collapsed}
				<LangSwitch onerror={(e) => (langError = errorMessage(e))} />
			{/if}
		</div>
		{#if !collapsed && langError}<p role="alert" class="px-2 text-danger">{langError}</p>{/if}
		<UserMenu {collapsed} />
		{#if !collapsed}
			<p class="px-2">
				Watchet ·
				<a
					href={LICENSE_URL}
					target="_blank"
					rel="noopener noreferrer"
					title={t('shell.license')}
					class="hover:text-text-primary"
				>
					AGPL-3.0
				</a>
				·
				<a
					href={SOURCE_URL}
					target="_blank"
					rel="noopener noreferrer"
					class="hover:text-text-primary"
				>
					{t('shell.source')}
				</a>
			</p>
		{/if}
	</div>
</aside>
