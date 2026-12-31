<script lang="ts">
	// Channels tab: list, add/edit dialog, test send, enable toggle, delete.
	import Bell from '@lucide/svelte/icons/bell';
	import Plus from '@lucide/svelte/icons/plus';
	import { api } from '#lib/api/http.js';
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
	import StoppedReports from '#lib/components/reports/StoppedReports.svelte';
	import * as Table from '#lib/components/ui/table/index.js';
	import { alertsPath } from './scope.js';

	/** `editing` and `dialogOpen` are bindable: the page header's "Add channel" button opens the dialog. */
	type Props = {
		/** null: the hub's own channels. */
		slug: string | null;
		channels: Resource<Channel[]>;
		canWrite: boolean;
		editing?: Channel | null;
		dialogOpen?: boolean;
	};
	let {
		slug,
		channels,
		canWrite,
		editing = $bindable(null),
		dialogOpen = $bindable(false)
	}: Props = $props();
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
			await api.patch(alertsPath(slug, `/channels/${c.id}`), { enabled });
		} catch (e) {
			toggleError = errorMessage(e);
		}
		void channels.refresh();
	}
</script>

{#if toggleError}<p role="alert" class="mb-3 text-[0.8125rem] text-danger">{toggleError}</p>{/if}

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
						ontested={() => void channels.refresh()}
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
		ontested={() => void channels.refresh()}
	/>
	<ConfirmDialog
		bind:open={deleteOpen}
		title={t('notifications.channel.delete_title', { name: deleting?.name ?? '' })}
		confirmLabel={t('common.delete')}
		description={t('notifications.channel.delete_text')}
		onconfirm={async () => {
			await api.del(alertsPath(slug, `/channels/${deleting?.id ?? ''}`));
			await channels.refresh();
		}}
	>
		{#if slug}<StoppedReports {slug} channel={deleting?.id} />{/if}
	</ConfirmDialog>
{/if}
