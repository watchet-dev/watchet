<script lang="ts">
	// Workspace block at the top of the sidebar (mockup L `.ws`). A menu only with more than one
	// workspace (stage-0 spec, "Shell"); switching keeps nothing of the old workspace.
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { goto } from '$app/navigation';
	import ChevronsUpDown from '@lucide/svelte/icons/chevrons-up-down';
	import Check from '@lucide/svelte/icons/check';
	import LayoutGrid from '@lucide/svelte/icons/layout-grid';
	import { ws } from '#lib/api/http.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { initials } from './nav-items.js';

	type Props = { slug: string | null; collapsed: boolean };
	let { slug, collapsed }: Props = $props();

	const list = $derived(auth.me?.memberships ?? []);
	const current = $derived(list.find((m) => m.workspace.slug === slug)?.workspace ?? null);
	const label = $derived(current?.name ?? slug ?? t('shell.ws.choose'));
	const box = $derived(
		`mb-4 flex h-10 w-full min-w-0 items-center gap-2.5 rounded-[0.5625rem] border border-border-default bg-surface text-left font-semibold ${collapsed ? 'justify-center px-0' : 'px-2.5'}`
	);
</script>

{#snippet face()}
	<span
		class="grid size-[1.375rem] shrink-0 place-items-center rounded-md bg-brand-blue/20 text-[0.625rem] font-bold text-info"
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
			{#if !collapsed}<ChevronsUpDown class="ml-auto size-3.5 shrink-0 text-text-muted" />{/if}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="start" sideOffset={4}>
			<DropdownMenu.Group>
				<DropdownMenu.GroupHeading
					class="px-2 pt-1 pb-1.5 text-[0.6875rem] font-semibold tracking-wider text-text-muted uppercase"
				>
					{t('shell.ws.title')}
				</DropdownMenu.GroupHeading>
				{#each list as m (m.workspace.id)}
					<DropdownMenu.Item onSelect={() => goto(ws(m.workspace.slug))}>
						<span class="truncate">{m.workspace.name}</span>
						{#if m.workspace.status === 'suspended'}
							<span class="text-xs text-warning">{t('shell.ws.suspended')}</span>
						{/if}
						{#if m.workspace.slug === slug}
							<Check class="ml-auto size-4 text-brand-blue" aria-hidden="true" />
						{/if}
					</DropdownMenu.Item>
				{/each}
			</DropdownMenu.Group>
			<DropdownMenu.Separator />
			<DropdownMenu.Item onSelect={() => goto('/?pick')}>
				<LayoutGrid class="size-4" aria-hidden="true" />{t('shell.ws.all')}
			</DropdownMenu.Item>
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{:else if current || slug}
	<div class={box} title={collapsed ? label : undefined}>{@render face()}</div>
{/if}
