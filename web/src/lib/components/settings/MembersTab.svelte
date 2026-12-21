<script lang="ts">
	// Members of a workspace (routes 22-24, S6): access changes need members.manage, removal
	// members.remove; the owner hands the workspace over. Nobody changes their own membership or
	// the owner's (S0-MEM-1, S6-OWN-2).
	import Users from '@lucide/svelte/icons/users';
	import { all, api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Member } from '#lib/api/types/settings.js';
	import { PERMISSIONS } from '#lib/api/types/core.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import StatusBadge from '#lib/components/common/StatusBadge.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { toast } from '#lib/components/common/toast.js';
	import MemberAccessDialog from './MemberAccessDialog.svelte';
	import { grantedKeys } from './permissions.js';

	type Props = { slug: string; wsId: string | null; selfId: string };
	let { slug, wsId, selfId }: Props = $props();

	const members = poll(() => all<Member>(ws(slug, '/members')), 30_000);
	$effect(() => members.start());

	const canManage = $derived(auth.can(slug, 'members.manage'));
	const canRemove = $derived(auth.can(slug, 'members.remove'));
	const isOwner = $derived(auth.role(slug) === 'owner');
	const hasActions = $derived(canManage || canRemove || isOwner);

	let editing = $state<Member | null>(null);
	let editOpen = $state(false);
	let pending = $state<{ member: Member; kind: 'remove' | 'owner' } | null>(null);
	let open = $state(false);

	function handleEdit(m: Member) {
		editing = m;
		editOpen = true;
	}

	function handleAsk(m: Member, kind: 'remove' | 'owner') {
		pending = { member: m, kind };
		open = true;
	}

	async function handleConfirm(token: string | undefined) {
		if (!pending) return;
		const { member, kind } = pending;
		if (kind === 'owner') {
			await api.post<Member>(ws(slug, '/owner'), { user_id: member.user.id }, { confirm: token });
			toast.success(t('settings.members.owner_done', { name: member.user.name }));
			await auth.load();
		} else {
			await api.del(ws(slug, `/members/${encodeURIComponent(member.user.id)}`), { confirm: token });
			toast.success(t('settings.members.removed', { name: member.user.name }));
		}
		void members.refresh();
	}

	function summary(m: Member) {
		const n = grantedKeys(m.role, m.permissions);
		return n === null ? '' : t('settings.members.keys', { n, total: PERMISSIONS.length });
	}
</script>

{#if members.loading && !members.data}
	<Skeleton rows={4} height={44} />
{:else if members.error && !members.data}
	<ErrorState error={members.error} scope="settings" onretry={members.refresh} />
{:else if members.data && members.data.length === 0}
	<Card.Root><EmptyState icon={Users} title={t('settings.members.empty')} /></Card.Root>
{:else if members.data}
	<Card.Root>
		<Table.Root>
			<Table.Header>
				<Table.Row>
					<Table.Head>{t('settings.members.col_member')}</Table.Head>
					<Table.Head class="w-56">{t('settings.members.col_role')}</Table.Head>
					<Table.Head class="w-40">{t('settings.members.col_since')}</Table.Head>
					{#if hasActions}
						<Table.Head class="w-72">
							<span class="sr-only">{t('settings.actions')}</span>
						</Table.Head>
					{/if}
				</Table.Row>
			</Table.Header>
			<Table.Body>
				{#each members.data as m (m.user.id)}
					{@const self = m.user.id === selfId}
					{@const owner = m.role === 'owner'}
					<Table.Row>
						<Table.Cell>
							<div class="flex items-center gap-2">
								<span class="font-medium text-text-primary">{m.user.name}</span>
								{#if self}<Badge>{t('settings.you')}</Badge>{/if}
								<!-- Only managers get `totp` (S18-WS-4). -->
								{#if m.totp === true}
									<StatusBadge tone="success" title={t('settings.members.totp_on_hint')}>
										{t('settings.members.totp_on')}
									</StatusBadge>
								{:else if m.totp === false}
									<Badge title={t('settings.members.totp_off_hint')}>
										{t('settings.members.totp_off')}
									</Badge>
								{/if}
							</div>
							<div class="text-xs text-text-tertiary">{m.user.email}</div>
						</Table.Cell>
						<Table.Cell>
							<div class="text-text-secondary">{t(`settings.role.${m.role}`)}</div>
							{#if summary(m)}<div class="text-xs text-text-tertiary">{summary(m)}</div>{/if}
						</Table.Cell>
						<Table.Cell class="text-text-tertiary">
							<TimeAgo ms={m.created} style="short" />
						</Table.Cell>
						{#if hasActions}
							<Table.Cell class="text-right">
								{#if !self && !owner}
									<div class="flex justify-end gap-1">
										{#if canManage}
											<Button size="sm" variant="ghost" onclick={() => handleEdit(m)}>
												{t('settings.members.edit')}
											</Button>
										{/if}
										{#if isOwner}
											<Button size="sm" variant="ghost" onclick={() => handleAsk(m, 'owner')}>
												{t('settings.members.make_owner')}
											</Button>
										{/if}
										{#if canRemove}
											<Button size="sm" variant="ghost" onclick={() => handleAsk(m, 'remove')}>
												{t('settings.members.remove')}
											</Button>
										{/if}
									</div>
								{/if}
							</Table.Cell>
						{/if}
					</Table.Row>
				{/each}
			</Table.Body>
		</Table.Root>
	</Card.Root>
{/if}

{#if editing && wsId}
	<MemberAccessDialog
		bind:open={editOpen}
		{slug}
		{wsId}
		member={editing}
		mine={auth.permissions(slug)}
		onsaved={() => void members.refresh()}
	/>
{/if}
{#if pending && wsId}
	{@const owner = pending.kind === 'owner'}
	<ConfirmDialog
		bind:open
		title={owner
			? t('settings.members.owner_title', { name: pending.member.user.name })
			: t('settings.members.remove_title', { name: pending.member.user.name })}
		description={owner ? t('settings.members.owner_text') : t('settings.members.remove_text')}
		confirmLabel={owner ? t('settings.members.make_owner') : t('settings.members.remove')}
		tone={owner ? 'primary' : 'danger'}
		confirmAction={{
			action: owner ? 'owner.transfer' : 'member.remove',
			target: `${wsId}:${pending.member.user.id}`
		}}
		scope="settings"
		onconfirm={handleConfirm}
	/>
{/if}
