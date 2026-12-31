<script lang="ts">
	// Avatar + name at the bottom of the sidebar; opens Account, About and Sign out.
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import { goto } from '$app/navigation';
	import UserRound from '@lucide/svelte/icons/user-round';
	import Info from '@lucide/svelte/icons/info';
	import LogOut from '@lucide/svelte/icons/log-out';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { toast } from '#lib/components/common/toast.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import AboutDialog from './AboutDialog.svelte';
	import { initials } from './nav-items.js';

	type Props = { collapsed: boolean };
	let { collapsed }: Props = $props();
	const user = $derived(auth.me?.user);
	let aboutOpen = $state(false);

	const signOut = () =>
		auth.logout().catch((e: unknown) => toast.error(t('shell.sign_out_failed'), errorMessage(e)));
</script>

{#if user}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger
			class="flex w-full min-w-0 cursor-pointer items-center gap-2.5 rounded-lg p-1 text-left text-[0.8125rem] text-text-secondary hover:bg-fill-hover"
			aria-label={t('shell.user_menu')}
			title={collapsed ? user.name : undefined}
		>
			<span
				class="grid size-7 shrink-0 place-items-center rounded-full border border-border-default bg-surface-raised text-[0.625rem] font-semibold"
				aria-hidden="true"
			>
				{initials(user.name, user.email)}
			</span>
			{#if !collapsed}<span class="truncate">{user.name}</span>{/if}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content side="top" align="start" sideOffset={6}>
			<div class="px-2 py-1.5">
				<div class="truncate text-[0.8125rem] font-semibold">{user.name}</div>
				<div class="truncate text-xs text-text-muted">{user.email}</div>
			</div>
			<DropdownMenu.Separator />
			<DropdownMenu.Item onSelect={() => goto('/account')}>
				<UserRound class="size-4" aria-hidden="true" />{t('shell.account')}
			</DropdownMenu.Item>
			<DropdownMenu.Item onSelect={() => (aboutOpen = true)}>
				<Info class="size-4" aria-hidden="true" />{t('shell.about')}
			</DropdownMenu.Item>
			<DropdownMenu.Item onSelect={signOut}>
				<LogOut class="size-4" aria-hidden="true" />{t('shell.sign_out')}
			</DropdownMenu.Item>
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/if}
<AboutDialog bind:open={aboutOpen} />
