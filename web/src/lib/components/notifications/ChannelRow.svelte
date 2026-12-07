<script lang="ts">
	import Pencil from '@lucide/svelte/icons/pencil';
	import Send from '@lucide/svelte/icons/send';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import { formatStamp, recentTime } from '#lib/utils/time.js';
	import TestSend from './TestSend.svelte';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	type Props = {
		channel: Channel;
		slug: string;
		canWrite: boolean;
		onedit: () => void;
		ondelete: () => void;
		ontoggle: (enabled: boolean) => void;
	};
	let { channel: c, slug, canWrite, onedit, ondelete, ontoggle }: Props = $props();
</script>

<Table.Row class="group">
	<Table.Cell>
		<div class="flex items-center gap-3">
			<span class="flex size-7 items-center justify-center rounded-md bg-info-tint text-info">
				<Send class="size-3.5" />
			</span>
			<div class="min-w-0">
				<p class="truncate font-medium">{c.name}</p>
				<p class="text-xs text-text-tertiary">{t(`notifications.type.${c.type}`)}</p>
			</div>
		</div>
	</Table.Cell>
	<Table.Cell class="font-mono text-xs text-text-secondary">{c.config.chat_id}</Table.Cell>
	<Table.Cell>
		{#if c.last_status === 'ok'}
			<Badge tone="success">{t('notifications.status.ok')}</Badge>
		{:else if c.last_status === 'failed'}
			<span title={c.last_error}>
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
				checked={c.enabled}
				aria-label={t('notifications.field.enabled')}
				onCheckedChange={ontoggle}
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
				<TestSend {slug} channelId={c.id} />
				<button
					type="button"
					class="flex size-7 items-center justify-center rounded-sm text-text-secondary hover:bg-fill-hover hover:text-text-primary"
					aria-label={t('common.edit')}
					onclick={onedit}
				>
					<Pencil class="size-4" />
				</button>
				<button
					type="button"
					class="flex size-7 items-center justify-center rounded-sm text-text-secondary hover:bg-danger-tint hover:text-danger"
					aria-label={t('common.delete')}
					onclick={ondelete}
				>
					<Trash2 class="size-4" />
				</button>
			</div>
		</Table.Cell>
	{/if}
</Table.Row>
