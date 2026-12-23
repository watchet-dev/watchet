<script lang="ts">
	// One status page of the workspace: whether it is on, its address and what it shows.
	import ExternalLink from '@lucide/svelte/icons/external-link';
	import Pencil from '@lucide/svelte/icons/pencil';
	import Trash2 from '@lucide/svelte/icons/trash-2';
	import type { StatusPage } from '#lib/api/types/status.js';
	import CopyButton from '#lib/components/common/CopyButton.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { itemKey, shownName } from './form.js';
	import { kindIcon } from './kinds.js';

	type Props = {
		page: StatusPage;
		canWrite: boolean;
		onedit: (p: StatusPage) => void;
		ondelete: (p: StatusPage) => void;
	};
	let { page: p, canWrite, onedit, ondelete }: Props = $props();
	const address = $derived(`${location.origin}/status/${p.slug}`);
</script>

<Card.Root class="gap-0 py-0">
	<div class="flex flex-wrap items-start gap-3 px-5 py-4">
		<div class="min-w-0 flex-1 basis-60">
			<div class="flex flex-wrap items-center gap-2">
				<h2 class="text-base font-semibold break-words">{p.title}</h2>
				<StatusBadge tone={p.enabled ? 'success' : 'neutral'}>
					{p.enabled ? t('status.on') : t('status.off')}
				</StatusBadge>
				{#if p.indexed}<StatusBadge tone="info" dot={false}>{t('status.indexed')}</StatusBadge>{/if}
			</div>
			<div class="mt-1 flex items-center gap-1">
				<span class="min-w-0 truncate font-mono text-xs text-text-tertiary" title={address}>
					{address}
				</span>
				<CopyButton text={address} />
			</div>
		</div>
		<div class="flex flex-wrap items-center gap-2">
			{#if p.enabled}
				<Button
					variant="outline"
					size="sm"
					href="/status/{p.slug}"
					target="_blank"
					rel="noreferrer"
				>
					<ExternalLink />{t('status.open')}
				</Button>
			{/if}
			{#if canWrite}
				<Button variant="outline" size="sm" onclick={() => onedit(p)}>
					<Pencil />{t('common.edit')}
				</Button>
				<Button
					variant="ghost"
					size="icon-sm"
					title={t('common.delete')}
					aria-label="{t('common.delete')}: {p.title}"
					onclick={() => ondelete(p)}
				>
					<Trash2 />
				</Button>
			{/if}
		</div>
	</div>
	<ul class="border-t border-border-subtle">
		{#each p.items as item (itemKey(item))}
			{@const Icon = kindIcon[item.kind]}
			<li
				class="flex items-center gap-2.5 border-b border-border-subtle px-5 py-2.5 text-sm last:border-b-0"
			>
				<Icon class="size-4 shrink-0 text-text-tertiary" aria-hidden="true" />
				<span class="min-w-0 truncate" title={shownName(item)}>{shownName(item)}</span>
				{#if item.public_name}
					<span class="min-w-0 truncate text-xs text-text-tertiary" title={item.name}>
						{item.name}
					</span>
				{/if}
				<span class="ml-auto shrink-0 text-xs text-text-tertiary">
					{item.kind === 'server'
						? item.metrics.map((m) => t(`status.metric.${m}`)).join(', ')
						: t(`status.kind.${item.kind}`)}
				</span>
			</li>
		{:else}
			<li class="px-5 py-3 text-sm text-text-tertiary">{t('status.no_blocks')}</li>
		{/each}
	</ul>
</Card.Root>
