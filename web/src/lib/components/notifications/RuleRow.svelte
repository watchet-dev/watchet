<script lang="ts">
	import Pencil from '@lucide/svelte/icons/pencil';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { Rule } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import { formatDurationShort } from '#lib/utils/format.js';
	import { kindLabel, thresholdUnit } from './kinds.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	type Props = {
		rule: Rule;
		target: string | undefined;
		channels: Map<string, string>;
		canWrite: boolean;
		onedit: () => void;
		ondelete: () => void;
		ontoggle: (v: boolean) => void;
	};
	let { rule: r, target, channels, canWrite, onedit, ondelete, ontoggle }: Props = $props();

	const condition = $derived(
		[
			r.threshold ? `≥ ${r.threshold}${thresholdUnit(r.kind)}` : '',
			r.duration_s
				? t('notifications.rule.for', { d: formatDurationShort(r.duration_s * 1000) })
				: ''
		]
			.filter(Boolean)
			.join(' ') || t('notifications.rule.at_once')
	);
	const routed = $derived(
		r.channel_ids.length
			? r.channel_ids.map((id) => channels.get(id) ?? '?').join(', ')
			: t('notifications.rule.default_channels')
	);
</script>

<Table.Row>
	<Table.Cell>
		<div class="flex items-center gap-2">
			<span class="font-medium">{kindLabel(r.kind)}</span>
			{#if r.mandatory}<Badge dot={false} tone="info">
					{t('notifications.rule.required')}
				</Badge>{/if}
		</div>
		{#if r.name && r.name !== r.kind}<p class="text-xs text-text-tertiary">{r.name}</p>{/if}
	</Table.Cell>
	<Table.Cell class={r.global ? 'text-text-tertiary' : ''}>
		{r.global ? t('notifications.rule.global') : (target ?? r.target_id)}
	</Table.Cell>
	<Table.Cell class="text-text-secondary tabular-nums">{condition}</Table.Cell>
	<Table.Cell class="text-text-secondary">
		{r.repeat_s
			? t('notifications.rule.every', { d: formatDurationShort(r.repeat_s * 1000) })
			: '—'}
	</Table.Cell>
	<Table.Cell class="max-w-[200px] truncate text-text-secondary" title={routed}>
		{routed}
	</Table.Cell>
	<Table.Cell>
		<span title={r.mandatory ? t('notifications.rule.mandatory_text') : undefined}>
			<Switch
				checked={r.enabled}
				aria-label={t('notifications.field.enabled')}
				disabled={!canWrite || r.mandatory}
				onCheckedChange={ontoggle}
			/>
		</span>
	</Table.Cell>
	{#if canWrite}
		<Table.Cell class="text-right">
			<div class="flex justify-end gap-1">
				<button
					type="button"
					class="flex size-7 items-center justify-center rounded-sm text-text-secondary hover:bg-fill-hover hover:text-text-primary"
					aria-label={t('common.edit')}
					onclick={onedit}
				>
					<Pencil class="size-4" />
				</button>
				{#if !r.global}
					<button
						type="button"
						class="flex size-7 items-center justify-center rounded-sm text-text-secondary hover:bg-danger-tint hover:text-danger"
						aria-label={t('common.delete')}
						onclick={ondelete}
					>
						<Trash2 class="size-4" />
					</button>
				{/if}
			</div>
		</Table.Cell>
	{/if}
</Table.Row>
