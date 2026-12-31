<script lang="ts">
	import { cn } from '#lib/utils.js';
	import { toneTile } from '#lib/components/common/styles.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import BellRing from '@lucide/svelte/icons/bell-ring';
	import Hash from '@lucide/svelte/icons/hash';
	import Mail from '@lucide/svelte/icons/mail';
	import MessageSquare from '@lucide/svelte/icons/message-square';
	import MessagesSquare from '@lucide/svelte/icons/messages-square';
	import Pencil from '@lucide/svelte/icons/pencil';
	import Send from '@lucide/svelte/icons/send';
	import Smartphone from '@lucide/svelte/icons/smartphone';
	import Webhook from '@lucide/svelte/icons/webhook';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import { formatStamp, recentTime } from '#lib/utils/time.js';
	import { channelTarget, isHubBot } from './channel.js';
	import { deliveryError } from './deliveryErrors.js';
	import TestSend from './TestSend.svelte';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	type Props = {
		channel: Channel;
		slug: string | null;
		canWrite: boolean;
		onedit: () => void;
		ondelete: () => void;
		ontoggle: (enabled: boolean) => void;
		ontested: () => void;
	};
	let { channel: c, slug, canWrite, onedit, ondelete, ontoggle, ontested }: Props = $props();

	const icons = {
		telegram: Send,
		webhook: Webhook,
		ntfy: BellRing,
		email: Mail,
		slack: Hash,
		discord: MessagesSquare,
		googlechat: MessageSquare,
		pushover: Smartphone
	};
	const Icon = $derived(icons[c.type]);
</script>

<Table.Row class="group">
	<Table.Cell>
		<div class="flex items-center gap-3">
			<span class={cn('flex size-7 items-center justify-center rounded-md', toneTile('info'))}>
				<Icon class="size-3.5" />
			</span>
			<div class="min-w-0">
				<p class="truncate font-medium">{c.name}</p>
				<p class="text-xs text-text-tertiary">
					{t(`notifications.type.${c.type}`)} · {t(`notifications.lang.${c.lang}`)} · {c.tz}
				</p>
			</div>
		</div>
	</Table.Cell>
	{#if isHubBot(c)}
		<Table.Cell class="text-text-secondary">
			<p class="truncate">{channelTarget(c)}</p>
			<p class="text-xs text-text-tertiary">{t('notifications.type.hub_bot_short')}</p>
		</Table.Cell>
	{:else}
		<Table.Cell class="max-w-[16rem] font-mono text-xs text-text-secondary">
			<p class="truncate" title={channelTarget(c)}>{channelTarget(c)}</p>
		</Table.Cell>
	{/if}
	<Table.Cell>
		{#if c.last_status === 'ok'}
			<Badge tone="success">{t('notifications.status.ok')}</Badge>
		{:else if c.last_status === 'failed'}
			<span title={deliveryError(c.last_error)}>
				<Badge tone="danger">{t('notifications.status.failed')}</Badge>
			</span>
		{:else}
			<Badge dot={false} tone="neutral">{t('notifications.status.never')}</Badge>
		{/if}
		{#if c.last_sent_ms}
			<span class="ml-2 text-xs text-text-tertiary" title={formatStamp(c.last_sent_ms)}>
				{recentTime(c.last_sent_ms)}
			</span>
		{/if}
	</Table.Cell>
	<Table.Cell>
		{#if c.is_default}<Badge dot={false} tone="info">
				{t('notifications.channel.default')}
			</Badge>{/if}
	</Table.Cell>
	<Table.Cell>
		{#if canWrite}
			<Switch
				bind:checked={() => c.enabled, (v: boolean) => ontoggle(v)}
				aria-label={t('notifications.field.enabled')}
			/>
		{:else}
			<span class="text-text-secondary">
				{c.enabled ? t('notifications.on') : t('notifications.off')}
			</span>
		{/if}
	</Table.Cell>
	{#if canWrite}
		<Table.Cell class="text-right">
			<div class="flex items-center justify-end gap-1">
				<TestSend {slug} channelId={c.id} {ontested} />
				<Button variant="ghost" size="icon-sm" aria-label={t('common.edit')} onclick={onedit}>
					<Pencil class="size-4" />
				</Button>
				<Button
					variant="ghost"
					size="icon-sm"
					class="hover:bg-danger-tint hover:text-danger"
					aria-label={t('common.delete')}
					onclick={ondelete}
				>
					<Trash2 class="size-4" />
				</Button>
			</div>
		</Table.Cell>
	{/if}
</Table.Row>
