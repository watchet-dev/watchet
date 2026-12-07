<script lang="ts">
	// Channels tab (Stage 1 A.11): list, add/edit dialog, test send, enable toggle, delete.
	import Bell from '@lucide/svelte/icons/bell';
	import Plus from '@lucide/svelte/icons/plus';
	import { api, ws } from '#lib/api/http.js';
	import type { Resource } from '#lib/api/poll.svelte.js';
	import type { Channel } from '#lib/api/types/notifications.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import { errorMessage } from '#lib/utils/errors.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import ChannelDialog from './ChannelDialog.svelte';
	import ChannelRow from './ChannelRow.svelte';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import * as Table from '#lib/components/ui/table/index.js';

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
			toggleError = errorMessage(e);
		}
		void channels.refresh();
	}
</script>

{#if canWrite && channels.data?.length}
	<div class="mb-4 flex justify-end">
		<Button variant="default" onclick={() => openDialog(null)}>
			<Plus class="size-4" />{t('notifications.channel.add')}
		</Button>
	</div>
{/if}
{#if toggleError}<p role="alert" class="mb-3 text-[13px] text-danger">{toggleError}</p>{/if}

{#if channels.error && !channels.data}
	<ErrorState error={channels.error} onretry={channels.refresh} />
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
			{#snippet actions()}
				{#if canWrite}
					<Button onclick={() => openDialog(null)}>
						<Plus class="size-4" />{t('notifications.channel.add')}
					</Button>
				{/if}
			{/snippet}
		</EmptyState>
	</div>
{:else}
	<div class="overflow-hidden rounded-xl border border-border-subtle bg-surface">
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>{t('notifications.col.channel')}</Table.Head>
					<Table.Head>{t('notifications.col.target')}</Table.Head>
					<Table.Head>{t('notifications.col.last')}</Table.Head>
					<Table.Head>{t('notifications.col.default')}</Table.Head>
					<Table.Head>{t('notifications.col.enabled')}</Table.Head>
					{#if canWrite}<Table.Head>
							<span class="sr-only">{t('notifications.col.actions')}</span>
						</Table.Head>{/if}
				</Table.Row>
			</Table.Header>
			<Table.Body>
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
			</Table.Body>
		</Table.Root>
	</div>
{/if}

{#if canWrite}
	<ChannelDialog
		bind:open={dialogOpen}
		{slug}
		channel={editing}
		onsaved={() => channels.refresh()}
	/>
	<ConfirmDialog
		bind:open={deleteOpen}
		title={t('notifications.channel.delete_title', { name: deleting?.name ?? '' })}
		confirmLabel={t('common.delete')}
		description={t('notifications.channel.delete_text')}
		onconfirm={async () => {
			await api.del(ws(slug, `/channels/${deleting?.id ?? ''}`));
			await channels.refresh();
		}}
	/>
{/if}
