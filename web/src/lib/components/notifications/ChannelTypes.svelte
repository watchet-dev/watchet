<script lang="ts">
	// The first step of Add channel (S9-UI-1): the hub's own bot, disabled while the hub has none
	// (admins get a link to set it up), or a bot of one's own.
	import Bot from '@lucide/svelte/icons/bot';
	import Send from '@lucide/svelte/icons/send';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { toneTile } from '#lib/components/common/styles.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { cn } from '#lib/utils.js';

	type Props = { bot: string; onpick: (type: 'hub_bot' | 'own') => void };
	let { bot, onpick }: Props = $props();

	const choices = $derived([
		{
			type: 'hub_bot' as const,
			icon: Bot,
			title: bot
				? t('notifications.type.hub_bot', { bot: `@${bot}` })
				: t('notifications.type.hub_bot_none'),
			text: bot ? t('notifications.type.hub_bot_text') : t('notifications.type.hub_bot_off'),
			disabled: !bot
		},
		{
			type: 'own' as const,
			icon: Send,
			title: t('notifications.type.own_bot'),
			text: t('notifications.type.telegram_text'),
			disabled: false
		}
	]);
</script>

<div class="space-y-3">
	{#each choices as c (c.type)}
		<Button
			variant="outline"
			disabled={c.disabled}
			onclick={() => onpick(c.type)}
			class="h-auto w-full justify-start gap-4 p-4 text-left font-normal whitespace-normal"
		>
			<span
				class={cn('flex size-10 shrink-0 items-center justify-center rounded-lg', toneTile('info'))}
			>
				<c.icon class="size-5" />
			</span>
			<span>
				<span class="block text-sm font-medium">{c.title}</span>
				<span class="block text-[0.8125rem] text-text-secondary">{c.text}</span>
			</span>
		</Button>
	{/each}
	{#if !bot && auth.me?.user.is_admin}
		<a href="/admin/settings#telegram" class="text-[0.8125rem] text-link hover:underline">
			{t('notifications.type.hub_bot_setup')}
		</a>
	{/if}
</div>
