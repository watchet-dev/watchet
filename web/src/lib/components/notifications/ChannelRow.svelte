<script lang="ts">
	import Pencil from '@lucide/svelte/icons/pencil';
	import Send from '@lucide/svelte/icons/send';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '../overview/Badge.svelte';
	import { ago, stamp } from '../overview/format.js';
	import TestSend from './TestSend.svelte';
	import Toggle from './Toggle.svelte';
	import { tdCls } from './ui.js';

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

<tr class="group border-t border-border-subtle hover:bg-fill-hover">
	<td class={tdCls}>
		<div class="flex items-center gap-3">
			<span class="flex size-7 items-center justify-center rounded-md bg-info-tint text-info">
				<Send class="size-3.5" />
			</span>
			<div class="min-w-0">
				<p class="truncate font-medium">{c.name}</p>
				<p class="text-xs text-text-tertiary">{t(`notifications.type.${c.type}`)}</p>
			</div>
		</div>
	</td>
	<td class="{tdCls} font-mono text-xs text-text-secondary">{c.config.chat_id}</td>
	<td class={tdCls}>
		{#if c.last_status === 'ok'}
			<Badge tone="success" dot>{t('notifications.status.ok')}</Badge>
		{:else if c.last_status === 'failed'}
			<span title={c.last_error}>
				<Badge tone="danger" dot>{t('notifications.status.failed')}</Badge>
			</span>
		{:else}
			<Badge tone="neutral">{t('notifications.status.never')}</Badge>
		{/if}
		{#if c.last_sent_ms}
			<span class="ml-2 text-xs text-text-tertiary" title={stamp(c.last_sent_ms)}>
				{ago(c.last_sent_ms)}
			</span>
		{/if}
	</td>
	<td class={tdCls}>
		{#if c.is_default}<Badge tone="info">{t('notifications.channel.default')}</Badge>{/if}
	</td>
	<td class={tdCls}>
		{#if canWrite}
			<Toggle checked={c.enabled} label={t('notifications.field.enabled')} onchange={ontoggle} />
		{:else}
			<span class="text-text-secondary">
				{c.enabled ? t('notifications.on') : t('notifications.off')}
			</span>
		{/if}
	</td>
	{#if canWrite}
		<td class="{tdCls} text-right">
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
		</td>
	{/if}
</tr>
