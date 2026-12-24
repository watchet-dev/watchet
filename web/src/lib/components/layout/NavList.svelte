<script lang="ts">
	// The sections of the sidebar as the user arranged them; the hidden ones open from "More" (S0-NAV-6).
	import ChevronDown from '@lucide/svelte/icons/chevron-down';
	import Ellipsis from '@lucide/svelte/icons/ellipsis';
	import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
	import { page } from '$app/state';
	import { t } from '#lib/i18n/index.svelte.js';
	import { navMenu } from '#lib/stores/nav-menu.svelte.js';
	import { status } from '#lib/stores/status.svelte.js';
	import { sumBadges } from './badges.js';
	import { isActive, type ShownItem } from './nav-items.js';
	import { isHidden, isSecondary } from './nav-layout.js';
	import { navRow } from './nav-row.js';
	import NavCount from './NavCount.svelte';
	import NavLink from './NavLink.svelte';

	type Props = {
		items: ShownItem[];
		collapsed: boolean;
		drawer: boolean;
		oncustomize: () => void;
		/** The "Customize menu" button, which takes the focus back when the mode closes. */
		customize?: HTMLButtonElement | null;
	};
	let { items, collapsed, drawer, oncustomize, customize = $bindable(null) }: Props = $props();

	const shown = $derived(items.filter((it) => !isHidden(navMenu.layout, it.id)));
	const hidden = $derived(items.filter((it) => isHidden(navMenu.layout, it.id)));
	const customizable = $derived(items.length > 1);
	const onHidden = $derived(hidden.some((it) => isActive(page.url.pathname, it)));

	let more = $state(false);
	$effect(() => {
		if (onHidden) more = true;
	});
	const badge = $derived(
		more
			? undefined
			: sumBadges(
					status.badges,
					hidden.map((it) => it.id)
				)
	);
	const uid = $props.id();
</script>

<nav aria-label={t('shell.nav')} class={['flex flex-col gap-0.5', !customizable && 'pb-4']}>
	{#each shown as it, i (it.id)}
		{#if i > 0 && isSecondary(it) && !isSecondary(shown[i - 1])}
			<div class="h-4" aria-hidden="true"></div>
		{/if}
		<NavLink item={it} {collapsed} {drawer} {oncustomize} />
	{/each}
	{#if hidden.length}
		<button
			type="button"
			class={['cursor-pointer', navRow(!more && onHidden, collapsed)]}
			title={collapsed ? t('shell.nav.more') : undefined}
			aria-expanded={more}
			aria-controls={more ? `${uid}-more` : undefined}
			onclick={() => (more = !more)}
		>
			<Ellipsis class="size-4.25" aria-hidden="true" />
			<span class={collapsed ? 'sr-only' : undefined}>{t('shell.nav.more')}</span>
			<NavCount {badge} {collapsed} />
			{#if !collapsed}
				<ChevronDown
					class={['size-3.5 transition-transform', !badge && 'ml-auto', more && 'rotate-180']}
					aria-hidden="true"
				/>
			{/if}
		</button>
		{#if more}
			<div
				id="{uid}-more"
				role="group"
				aria-label={t('shell.nav.more')}
				class={['flex flex-col gap-0.5', collapsed ? 'rounded-lg bg-surface' : 'pl-3']}
			>
				{#each hidden as it (it.id)}
					<NavLink item={it} {collapsed} {drawer} {oncustomize} />
				{/each}
			</div>
		{/if}
	{/if}
</nav>

{#if customizable}
	<button
		bind:this={customize}
		type="button"
		class={[
			'mt-1 mb-4 flex h-8 cursor-pointer items-center gap-[0.6875rem] rounded-lg px-2.5 text-xs text-text-muted transition-colors hover:bg-fill-hover hover:text-text-primary',
			collapsed && 'justify-center px-0'
		]}
		title={collapsed ? t('shell.nav.customize') : undefined}
		onclick={oncustomize}
	>
		<span class="grid w-4.25 place-items-center">
			<SlidersHorizontal class="size-3.5" aria-hidden="true" />
		</span>
		<span class={collapsed ? 'sr-only' : undefined}>{t('shell.nav.customize')}</span>
	</button>
{/if}
