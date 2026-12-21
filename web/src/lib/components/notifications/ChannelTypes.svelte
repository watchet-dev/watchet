<script lang="ts">
	// The first step of Add channel (S9-UI-1, S15-UI-1): the hub's own bot, disabled while the hub
	// has none, a bot of one's own, a webhook, ntfy, and email, disabled while the hub has no SMTP
	// settings. Admins get a link to set up what is missing.
	import Bot from '@lucide/svelte/icons/bot';
	import BellRing from '@lucide/svelte/icons/bell-ring';
	import Mail from '@lucide/svelte/icons/mail';
	import Send from '@lucide/svelte/icons/send';
	import Webhook from '@lucide/svelte/icons/webhook';
	import { api } from '#lib/api/http.js';
	import type { HubBotName, SMTPState } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { toneTile } from '#lib/components/common/styles.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { cn } from '#lib/utils.js';
	import type { ChannelChoice } from './channel.js';

	/** `bot` is bindable: the hub bot's link form needs its name. */
	type Props = { bot: string; onpick: (choice: ChannelChoice) => void };
	let { bot = $bindable(''), onpick }: Props = $props();

	let smtp = $state(false);

	// A failed read leaves the choice disabled: the hub refuses it anyway.
	$effect(() => {
		void api
			.get<HubBotName>('/telegram-bot')
			.then((b) => (bot = b.username))
			.catch(() => (bot = ''));
		void api
			.get<SMTPState>('/smtp')
			.then((s) => (smtp = s.configured))
			.catch(() => (smtp = false));
	});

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
		},
		{
			type: 'webhook' as const,
			icon: Webhook,
			title: t('notifications.type.webhook'),
			text: t('notifications.type.webhook_text'),
			disabled: false
		},
		{
			type: 'ntfy' as const,
			icon: BellRing,
			title: t('notifications.type.ntfy'),
			text: t('notifications.type.ntfy_text'),
			disabled: false
		},
		{
			type: 'email' as const,
			icon: Mail,
			title: t('notifications.type.email'),
			text: smtp ? t('notifications.type.email_text') : t('notifications.type.email_off'),
			disabled: !smtp
		}
	]);
	const isAdmin = $derived(!!auth.me?.user.is_admin);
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
	{#if isAdmin && (!bot || !smtp)}
		<div class="flex flex-col gap-1">
			{#if !bot}
				<a href="/admin/settings#telegram" class="text-[0.8125rem] text-link hover:underline">
					{t('notifications.type.hub_bot_setup')}
				</a>
			{/if}
			{#if !smtp}
				<a href="/admin/settings#email" class="text-[0.8125rem] text-link hover:underline">
					{t('notifications.type.email_setup')}
				</a>
			{/if}
		</div>
	{/if}
</div>
