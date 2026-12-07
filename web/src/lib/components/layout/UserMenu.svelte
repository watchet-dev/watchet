<script lang="ts">
	// Avatar + name at the bottom of the sidebar; opens Account and Sign out.
	import { DropdownMenu } from 'bits-ui';
	import { goto } from '$app/navigation';
	import UserRound from '@lucide/svelte/icons/user-round';
	import LogOut from '@lucide/svelte/icons/log-out';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { initials } from './nav-items.js';
	import { menuContent, menuItem } from './menu.js';

	type Props = { collapsed: boolean };
	let { collapsed }: Props = $props();
	const user = $derived(auth.me?.user);
</script>

{#if user}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger
			class="flex w-full min-w-0 items-center gap-2.5 rounded-lg p-1 text-left text-[13px] text-text-secondary hover:bg-fill-hover"
			aria-label={t('shell.user_menu')}
			title={collapsed ? user.name : undefined}
		>
			<span
				class="grid size-7 shrink-0 place-items-center rounded-full border border-border-default bg-surface-raised text-[10px] font-semibold"
				aria-hidden="true"
			>
				{initials(user.name, user.email)}
			</span>
			{#if !collapsed}<span class="truncate">{user.name}</span>{/if}
		</DropdownMenu.Trigger>
		<DropdownMenu.Portal>
			<DropdownMenu.Content side="top" align="start" sideOffset={6} class={menuContent}>
				<div class="px-2 py-1.5">
					<div class="truncate text-[13px] font-semibold">{user.name}</div>
					<div class="truncate text-xs text-text-muted">{user.email}</div>
				</div>
				<DropdownMenu.Separator class="my-1 h-px bg-line" />
				<DropdownMenu.Item class={menuItem} onSelect={() => goto('/account')}>
					<UserRound size={16} aria-hidden="true" />{t('shell.account')}
				</DropdownMenu.Item>
				<DropdownMenu.Item class={menuItem} onSelect={() => auth.logout()}>
					<LogOut size={16} aria-hidden="true" />{t('shell.sign_out')}
				</DropdownMenu.Item>
			</DropdownMenu.Content>
		</DropdownMenu.Portal>
	</DropdownMenu.Root>
{/if}
