<script lang="ts">
	import { Button } from '#lib/components/ui/button/index.js';
	import Pencil from '@lucide/svelte/icons/pencil';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { Channel, Rule } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '#lib/components/common/StatusBadge.svelte';
	import { formatDurationShort } from '#lib/utils/format.js';
	import { hasWarnDays, kindLabel, thresholdUnit } from './kinds.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import * as Table from '#lib/components/ui/table/index.js';

	type Props = {
		rule: Rule;
		target: string | undefined;
		channels: Map<string, Channel>;
		canWrite: boolean;
		onedit: () => void;
		ondelete: () => void;
		ontoggle: (v: boolean) => void;
	};
	let { rule: r, target, channels, canWrite, onedit, ondelete, ontoggle }: Props = $props();

	const condition = $derived(
		[
			hasWarnDays(r.kind)
				? r.threshold && !r.global
					? t('notifications.rule.warn_days', { n: r.threshold })
					: ''
				: r.threshold
					? `≥ ${r.threshold}${thresholdUnit(r.kind)}`
					: '',
			r.duration_s
				? t('notifications.rule.for', { d: formatDurationShort(r.duration_s * 1000) })
				: ''
		]
			.filter(Boolean)
			.join(' ') || t('notifications.rule.at_once')
	);
	const names = $derived(r.channel_ids.map((id) => channels.get(id)?.name ?? '?').join(', '));
	// The hub sends to the default channels while every channel of the rule is off (S1-ENG-11).
	const allOff = $derived(
		r.channel_ids.length > 0 && r.channel_ids.every((id) => channels.get(id)?.enabled === false)
	);
	const routed = $derived(
		allOff
			? t('notifications.rule.channels_off', { names })
			: names || t('notifications.rule.default_channels')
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
	<Table.Cell
		class="max-w-[12.5rem] truncate {allOff ? 'text-warning' : 'text-text-secondary'}"
		title={routed}
	>
		{routed}
	</Table.Cell>
	<Table.Cell>
		<span title={r.mandatory ? t('notifications.rule.mandatory_text') : undefined}>
			<Switch
				bind:checked={() => r.enabled, (v: boolean) => ontoggle(v)}
				aria-label={t('notifications.field.enabled')}
				disabled={!canWrite || r.mandatory}
			/>
		</span>
	</Table.Cell>
	{#if canWrite}
		<Table.Cell class="text-right">
			<div class="flex justify-end gap-1">
				<Button variant="ghost" size="icon-sm" aria-label={t('common.edit')} onclick={onedit}>
					<Pencil class="size-4" />
				</Button>
				{#if !r.global}
					<Button
						variant="ghost"
						size="icon-sm"
						class="hover:bg-danger-tint hover:text-danger"
						aria-label={t('common.delete')}
						onclick={ondelete}
					>
						<Trash2 class="size-4" />
					</Button>
				{/if}
			</div>
		</Table.Cell>
	{/if}
</Table.Row>
