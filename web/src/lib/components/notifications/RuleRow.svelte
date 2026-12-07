<script lang="ts">
	import Pencil from '@lucide/svelte/icons/pencil';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { Rule } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from '../overview/Badge.svelte';
	import { duration } from '../overview/format.js';
	import { kindLabel, thresholdUnit } from './kinds.js';
	import Toggle from './Toggle.svelte';
	import { tdCls } from './ui.js';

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
			r.duration_s ? t('notifications.rule.for', { d: duration(r.duration_s * 1000) }) : ''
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

<tr class="border-t border-border-subtle hover:bg-fill-hover">
	<td class={tdCls}>
		<div class="flex items-center gap-2">
			<span class="font-medium">{kindLabel(r.kind)}</span>
			{#if r.mandatory}<Badge tone="info">{t('notifications.rule.required')}</Badge>{/if}
		</div>
		{#if r.name && r.name !== r.kind}<p class="text-xs text-text-tertiary">{r.name}</p>{/if}
	</td>
	<td class="{tdCls} {r.global ? 'text-text-tertiary' : ''}">
		{r.global ? t('notifications.rule.global') : (target ?? r.target_id)}
	</td>
	<td class="{tdCls} text-text-secondary tabular-nums">{condition}</td>
	<td class="{tdCls} text-text-secondary">
		{r.repeat_s ? t('notifications.rule.every', { d: duration(r.repeat_s * 1000) }) : '—'}
	</td>
	<td class="{tdCls} max-w-[200px] truncate text-text-secondary" title={routed}>{routed}</td>
	<td class={tdCls}>
		<span title={r.mandatory ? t('notifications.rule.mandatory_text') : undefined}>
			<Toggle
				checked={r.enabled}
				label={t('notifications.field.enabled')}
				disabled={!canWrite || r.mandatory}
				onchange={ontoggle}
			/>
		</span>
	</td>
	{#if canWrite}
		<td class="{tdCls} text-right">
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
		</td>
	{/if}
</tr>
