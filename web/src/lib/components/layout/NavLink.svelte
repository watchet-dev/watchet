<script lang="ts">
	// One section of the sidebar. A right click offers to put it under "More" or back (S0-NAV-6); on a phone the
	// browser keeps its own menu for links, sections are hidden in the customizing mode. bits-ui takes a trigger out of
	// the tab order, a link stays in it.
	import ExternalLink from '@lucide/svelte/icons/external-link';
	import Eye from '@lucide/svelte/icons/eye';
	import EyeOff from '@lucide/svelte/icons/eye-off';
	import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
	import { page } from '$app/state';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { navMenu } from '#lib/stores/nav-menu.svelte.js';
	import { status } from '#lib/stores/status.svelte.js';
	import { isActive, type ShownItem } from './nav-items.js';
	import { canHide, isHidden, withHidden } from './nav-layout.js';
	import { navRow } from './nav-row.js';
	import NavCount from './NavCount.svelte';

	type Props = {
		item: ShownItem;
		collapsed: boolean;
		drawer: boolean;
		oncustomize: () => void;
	};
	let { item, collapsed, drawer, oncustomize }: Props = $props();

	const on = $derived(isActive(page.url.pathname, item));
	const hidden = $derived(isHidden(navMenu.layout, item.id));

	function hide() {
		const id = item.id;
		navMenu.saveWithUndo(
			withHidden(navMenu.layout, id, true),
			t('shell.nav.now_hidden', { name: t(item.labelKey) }),
			() => navMenu.setHidden(id, false)
		);
	}
</script>

<ContextMenu.Root>
	<ContextMenu.Trigger disabled={drawer}>
		{#snippet child({ props })}
			<a
				{...props}
				tabindex={undefined}
				href={item.to}
				aria-current={on ? 'page' : undefined}
				title={collapsed ? t(item.labelKey) : undefined}
				class={navRow(on, collapsed)}
			>
				<item.icon class={['size-4.25', on && 'text-brand-blue']} aria-hidden="true" />
				<span class={collapsed ? 'sr-only' : 'truncate'}>{t(item.labelKey)}</span>
				<NavCount badge={status.badges[item.id]} {collapsed} />
			</a>
		{/snippet}
	</ContextMenu.Trigger>
	<ContextMenu.Content>
		<ContextMenu.Item onSelect={() => window.open(item.to, '_blank', 'noopener')}>
			<ExternalLink aria-hidden="true" />{t('shell.nav.new_tab')}
		</ContextMenu.Item>
		<ContextMenu.Separator />
		{#if hidden}
			<ContextMenu.Item onSelect={() => navMenu.setHidden(item.id, false)}>
				<Eye aria-hidden="true" />{t('shell.nav.show')}
			</ContextMenu.Item>
		{:else if canHide(item.id)}
			<ContextMenu.Item onSelect={hide}>
				<EyeOff aria-hidden="true" />{t('shell.nav.hide')}
			</ContextMenu.Item>
		{/if}
		<ContextMenu.Item onSelect={oncustomize}>
			<SlidersHorizontal aria-hidden="true" />{t('shell.nav.customize')}
		</ContextMenu.Item>
	</ContextMenu.Content>
</ContextMenu.Root>
