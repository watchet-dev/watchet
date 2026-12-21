<script lang="ts">
	// The first step of Add channel (S9-UI-1, S15-UI-1, S16-UI-1), in two columns. First the two types
	// a hub admin sets up: the hub's own bot, disabled while the hub has none, and email, disabled while
	// the hub has no SMTP settings; admins get a link under a disabled one to set it up. Below a thin
	// line, the rest: a bot of one's own, a webhook, ntfy, Slack or Mattermost, Discord, Google Chat
	// and Pushover.
	import Bot from '@lucide/svelte/icons/bot';
	import BellRing from '@lucide/svelte/icons/bell-ring';
	import Hash from '@lucide/svelte/icons/hash';
	import Mail from '@lucide/svelte/icons/mail';
	import MessageSquare from '@lucide/svelte/icons/message-square';
	import MessagesSquare from '@lucide/svelte/icons/messages-square';
	import Send from '@lucide/svelte/icons/send';
	import Smartphone from '@lucide/svelte/icons/smartphone';
	import Webhook from '@lucide/svelte/icons/webhook';
	import { api } from '#lib/api/http.js';
	import type { HubBotName, SMTPState } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { toneTile } from '#lib/components/common/styles.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Separator } from '#lib/components/ui/separator/index.js';
	import { cn } from '#lib/utils.js';
	import type { ChannelChoice } from './channel.js';

	/** `bot` is bindable: the hub bot's link form needs its name. */
	type Props = { bot: string; onpick: (choice: ChannelChoice) => void };
	let { bot = $bindable(''), onpick }: Props = $props();

	type Choice = {
		type: ChannelChoice;
		icon: typeof Bot;
		title: string;
		text: string;
		disabled: boolean;
		setup: { href: string; text: string } | null;
	};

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

	const hubChoices: Choice[] = $derived([
		{
			type: 'hub_bot',
			icon: Bot,
			title: bot
				? t('notifications.type.hub_bot', { bot: `@${bot}` })
				: t('notifications.type.hub_bot_none'),
			text: bot ? t('notifications.type.hub_bot_text') : t('notifications.type.hub_bot_off'),
			disabled: !bot,
			setup: { href: '/admin/settings#telegram', text: t('notifications.type.hub_bot_setup') }
		},
		{
			type: 'email',
			icon: Mail,
			title: t('notifications.type.email'),
			text: smtp ? t('notifications.type.email_text') : t('notifications.type.email_off'),
			disabled: !smtp,
			setup: { href: '/admin/settings#email', text: t('notifications.type.email_setup') }
		}
	]);
	const otherChoices: Choice[] = $derived([
		{
			type: 'own',
			icon: Send,
			title: t('notifications.type.own_bot'),
			text: t('notifications.type.telegram_text'),
			disabled: false,
			setup: null
		},
		{
			type: 'webhook',
			icon: Webhook,
			title: t('notifications.type.webhook'),
			text: t('notifications.type.webhook_text'),
			disabled: false,
			setup: null
		},
		{
			type: 'ntfy',
			icon: BellRing,
			title: t('notifications.type.ntfy'),
			text: t('notifications.type.ntfy_text'),
			disabled: false,
			setup: null
		},
		...(
			[
				['slack', Hash],
				['discord', MessagesSquare],
				['googlechat', MessageSquare],
				['pushover', Smartphone]
			] as const
		).map(([type, icon]) => ({
			type,
			icon,
			title: t(`notifications.type.${type}`),
			text: t(`notifications.type.${type}_text`),
			disabled: false,
			setup: null
		}))
	]);
	const isAdmin = $derived(!!auth.me?.user.is_admin);
</script>

{#snippet choice(c: Choice)}
	<div class="flex flex-col gap-2">
		<Button
			variant="outline"
			disabled={c.disabled}
			onclick={() => onpick(c.type)}
			class="h-auto w-full flex-1 items-start justify-start gap-4 p-4 text-left font-normal whitespace-normal"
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
		{#if isAdmin && c.disabled && c.setup}
			<a href={c.setup.href} class="block text-[0.8125rem] text-link hover:underline">
				{c.setup.text}
			</a>
		{/if}
	</div>
{/snippet}

<div class="flex flex-col gap-4">
	<div class="grid gap-3 sm:grid-cols-2">
		{#each hubChoices as c (c.type)}
			{@render choice(c)}
		{/each}
	</div>
	<Separator />
	<div class="grid gap-3 sm:grid-cols-2">
		{#each otherChoices as c (c.type)}
			{@render choice(c)}
		{/each}
	</div>
</div>
