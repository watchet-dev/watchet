<script lang="ts">
	// Channels tab (Stage 1 A.11): list, add/edit dialog, test send, enable toggle, delete.
	import Bell from '@lucide/svelte/icons/bell';
	import Plus from '@lucide/svelte/icons/plus';
	import { api, ws } from '#lib/api/http.js';
	import type { Resource } from '#lib/api/poll.svelte.js';
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Button from '../overview/Button.svelte';
	import EmptyState from '../overview/EmptyState.svelte';
	import ErrorCallout from '../overview/ErrorCallout.svelte';
	import { errorText } from '../overview/format.js';
	import Skeleton from '../overview/Skeleton.svelte';
	import ChannelDialog from './ChannelDialog.svelte';
	import ChannelRow from './ChannelRow.svelte';
	import ConfirmDelete from './ConfirmDelete.svelte';
	import { thCls } from './ui.js';

	type Props = { slug: string; channels: Resource<Channel[]>; canWrite: boolean };
	let { slug, channels, canWrite }: Props = $props();

	let editing = $state<Channel | null>(null);
	let dialogOpen = $state(false);
	let deleting = $state<Channel | null>(null);
	let deleteOpen = $state(false);
	let toggleError = $state<string | null>(null);

	function openDialog(c: Channel | null) {
		editing = c;
		dialogOpen = true;
	}

	async function handleToggle(c: Channel, enabled: boolean) {
		toggleError = null;
		try {
			await api.patch(ws(slug, `/channels/${c.id}`), { enabled });
		} catch (e) {
			toggleError = errorText(e);
		}
		void channels.refresh();
	}
</script>

{#if canWrite && channels.data?.length}
	<div class="mb-4 flex justify-end">
		<Button variant="primary" onclick={() => openDialog(null)}>
			<Plus class="size-4" />{t('notifications.channel.add')}
		</Button>
	</div>
{/if}
{#if toggleError}<p role="alert" class="mb-3 text-[13px] text-danger">{toggleError}</p>{/if}

{#if channels.error && !channels.data}
	<ErrorCallout error={channels.error} onretry={channels.refresh} />
{:else if !channels.data}
	<Skeleton class="h-40 rounded-xl" />
{:else if channels.data.length === 0}
	<div class="rounded-xl border border-border-subtle bg-surface">
		<EmptyState
			icon={Bell}
			title={t('notifications.channel.empty')}
			text={canWrite
				? t('notifications.channel.empty_text')
				: t('notifications.channel.empty_observer')}
		>
			{#if canWrite}
				<Button variant="primary" onclick={() => openDialog(null)}>
					<Plus class="size-4" />{t('notifications.channel.add')}
				</Button>
			{/if}
		</EmptyState>
	</div>
{:else}
	<div class="overflow-hidden rounded-xl border border-border-subtle bg-surface">
		<table class="w-full">
			<thead>
				<tr>
					<th class={thCls}>{t('notifications.col.channel')}</th>
					<th class={thCls}>{t('notifications.col.target')}</th>
					<th class={thCls}>{t('notifications.col.last')}</th>
					<th class={thCls}>{t('notifications.col.default')}</th>
					<th class={thCls}>{t('notifications.col.enabled')}</th>
					{#if canWrite}<th class={thCls}>
							<span class="sr-only">{t('notifications.col.actions')}</span>
						</th>{/if}
				</tr>
			</thead>
			<tbody>
				{#each channels.data as c (c.id)}
					<ChannelRow
						channel={c}
						{slug}
						{canWrite}
						onedit={() => openDialog(c)}
						ondelete={() => {
							deleting = c;
							deleteOpen = true;
						}}
						ontoggle={(v: boolean) => handleToggle(c, v)}
					/>
				{/each}
			</tbody>
		</table>
	</div>
{/if}

{#if canWrite}
	<ChannelDialog
		bind:open={dialogOpen}
		{slug}
		channel={editing}
		onsaved={() => channels.refresh()}
	/>
	<ConfirmDelete
		bind:open={deleteOpen}
		title={t('notifications.channel.delete_title', { name: deleting?.name ?? '' })}
		text={t('notifications.channel.delete_text')}
		ondelete={async () => {
			await api.del(ws(slug, `/channels/${deleting?.id ?? ''}`));
			await channels.refresh();
		}}
	/>
{/if}
