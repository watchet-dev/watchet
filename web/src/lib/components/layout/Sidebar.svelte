<script lang="ts">
	// Left sidebar: wordmark, workspace block, nav, then hub status, language
	// and the user menu at the bottom. Collapses to icons.
	import { tick } from 'svelte';
	import PanelLeftClose from '@lucide/svelte/icons/panel-left-close';
	import PanelLeftOpen from '@lucide/svelte/icons/panel-left-open';
	import { nav } from '#lib/nav.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { connection } from '#lib/stores/connection.svelte.js';
	import { navMenu } from '#lib/stores/nav-menu.svelte.js';
	import { prefs } from '#lib/stores/prefs.svelte.js';
	import { status } from '#lib/stores/status.svelte.js';
	import StatusDot from '#lib/components/common/StatusDot.svelte';
	import { errorMessage } from '#lib/utils/errors.js';
	import { shownNav } from './nav-items.js';
	import { arrange } from './nav-layout.js';
	import LangSwitch from './LangSwitch.svelte';
	import NavEditor from './NavEditor.svelte';
	import NavList from './NavList.svelte';
	import UserMenu from './UserMenu.svelte';
	import WorkspaceSwitcher from './WorkspaceSwitcher.svelte';
	import { LICENSE_URL, SOURCE_URL } from './source.js';
	import Wordmark from './Wordmark.svelte';

	// `drawer`: rendered inside the mobile drawer, always expanded and without the collapse button.
	type Props = { slug: string | null; drawer?: boolean };
	let { slug, drawer = false }: Props = $props();

	// The menu is customized at full width (S0-NAV-5).
	let editing = $state(false);
	let customize = $state<HTMLButtonElement | null>(null);
	const collapsed = $derived(!drawer && prefs.sidebarCollapsed && !editing);
	function toggle() {
		const collapse = !collapsed;
		editing = false;
		if (prefs.sidebarCollapsed !== collapse) prefs.toggleSidebar();
	}
	async function closeEditor() {
		editing = false;
		await tick();
		customize?.focus({ preventScroll: true });
	}
	let langError = $state('');
	$effect(() => {
		if (!langError) return;
		const id = setTimeout(() => (langError = ''), 6000);
		return () => clearTimeout(id);
	});
	const items = $derived(
		shownNav(arrange(nav, navMenu.layout), {
			slug,
			role: slug ? auth.role(slug) : null,
			isAdmin: auth.isAdmin
		})
	);
	$effect(() => {
		if (slug) return status.watch(slug);
	});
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
		'flex flex-col gap-0.5 overflow-y-auto bg-canvas px-3 py-[1.125rem] *:shrink-0',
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
				onclick={toggle}
			>
				{#if collapsed}<PanelLeftOpen class="size-4" />{:else}<PanelLeftClose class="size-4" />{/if}
			</Button>{/if}
	</div>

	<WorkspaceSwitcher {slug} {collapsed} />

	{#if editing}
		<NavEditor {items} onclose={closeEditor} />
	{:else}
		<NavList {items} {collapsed} {drawer} bind:customize oncustomize={() => (editing = true)} />
	{/if}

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
