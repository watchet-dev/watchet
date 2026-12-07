<script lang="ts">
	// Workspace block at the top of the sidebar (mockup L `.ws`). A menu only with more than one
	// workspace (stage-0 spec, "Shell"); switching keeps nothing of the old workspace.
	import { DropdownMenu } from 'bits-ui';
	import { goto } from '$app/navigation';
	import ChevronsUpDown from '@lucide/svelte/icons/chevrons-up-down';
	import Check from '@lucide/svelte/icons/check';
	import LayoutGrid from '@lucide/svelte/icons/layout-grid';
	import { ws } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { initials } from './nav-items.js';
	import { menuContent, menuItem } from './menu.js';

	type Props = { slug: string | null; collapsed: boolean };
	let { slug, collapsed }: Props = $props();

	const list = $derived(auth.me?.memberships ?? []);
	const current = $derived(list.find((m) => m.workspace.slug === slug)?.workspace ?? null);
	const label = $derived(current?.name ?? slug ?? t('shell.ws.choose'));
	const box =
		'mb-4 flex h-10 w-full min-w-0 items-center gap-2.5 rounded-[9px] border border-border-default bg-surface px-2.5 text-left font-semibold';
</script>

{#snippet face()}
	<span
		class="grid size-[22px] shrink-0 place-items-center rounded-md bg-brand-blue/20 text-[10px] font-bold text-info"
		aria-hidden="true"
	>
		{initials(label, label)}
	</span>
	{#if !collapsed}<span class="truncate">{label}</span>{/if}
{/snippet}

{#if list.length > 1 || (!current && list.length > 0)}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger
			class="{box} hover:border-border-strong"
			aria-label={t('shell.ws.switch')}
			title={collapsed ? label : undefined}
		>
			{@render face()}
			{#if !collapsed}<ChevronsUpDown size={14} class="ml-auto shrink-0 text-text-muted" />{/if}
		</DropdownMenu.Trigger>
		<DropdownMenu.Portal>
			<DropdownMenu.Content align="start" sideOffset={4} class={menuContent}>
				<DropdownMenu.Group>
					<DropdownMenu.GroupHeading
						class="px-2 pt-1 pb-1.5 text-[11px] font-semibold tracking-wider text-text-muted uppercase"
					>
						{t('shell.ws.title')}
					</DropdownMenu.GroupHeading>
					{#each list as m (m.workspace.id)}
						<DropdownMenu.Item class={menuItem} onSelect={() => goto(ws(m.workspace.slug))}>
							<span class="truncate">{m.workspace.name}</span>
							{#if m.workspace.status === 'suspended'}
								<span class="text-xs text-warning">{t('shell.ws.suspended')}</span>
							{/if}
							{#if m.workspace.slug === slug}
								<Check size={16} class="ml-auto text-brand-blue" aria-hidden="true" />
							{/if}
						</DropdownMenu.Item>
					{/each}
				</DropdownMenu.Group>
				<DropdownMenu.Separator class="my-1 h-px bg-line" />
				<DropdownMenu.Item class={menuItem} onSelect={() => goto('/?pick')}>
					<LayoutGrid size={16} aria-hidden="true" />{t('shell.ws.all')}
				</DropdownMenu.Item>
			</DropdownMenu.Content>
		</DropdownMenu.Portal>
	</DropdownMenu.Root>
{:else if current || slug}
	<div class={box} title={collapsed ? label : undefined}>{@render face()}</div>
{/if}
