<script lang="ts">
	// Members of a workspace (routes 22-24): role change and removal for developers and admins,
	// read-only for observers. Nobody changes their own membership here (S0-MEM-1).
	import Pager from '#lib/components/common/Pager.svelte';
	import Users from '@lucide/svelte/icons/users';
	import { all, api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Member, Role } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Table from '#lib/components/ui/table/index.js';
	import ConfirmDialog from '#lib/components/common/ConfirmDialog.svelte';
	import EmptyState from '#lib/components/common/EmptyState.svelte';
	import ErrorState from '#lib/components/common/ErrorState.svelte';
	import NativeSelect from '#lib/components/common/NativeSelect.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import TimeAgo from '#lib/components/common/TimeAgo.svelte';
	import { toast } from '#lib/components/common/toast.js';

	type Props = { slug: string; wsId: string | null; canWrite: boolean; selfId: string };
	let { slug, wsId, canWrite, selfId }: Props = $props();

	const members = poll(() => all<Member>(ws(slug, '/members')), 30_000);
	$effect(() => members.start());

	let pending = $state<{ member: Member; role: Role | null } | null>(null);
	let open = $state(false);

	const roles = $derived([
		{ value: 'developer', label: t('settings.role.developer') },
		{ value: 'observer', label: t('settings.role.observer') }
	]);

	function handleRole(m: Member, e: Event & { currentTarget: HTMLSelectElement }) {
		const role = e.currentTarget.value as Role;
		e.currentTarget.value = m.role;
		pending = { member: m, role };
		open = true;
	}

	function handleRemove(m: Member) {
		pending = { member: m, role: null };
		open = true;
	}

	async function handleConfirm(token: string | undefined) {
		if (!pending) return;
		const { member, role } = pending;
		const path = ws(slug, `/members/${encodeURIComponent(member.user.id)}`);
		if (role) {
			await api.patch<Member>(path, { role }, { confirm: token });
			toast.success(t('settings.members.role_changed', { name: member.user.name }));
		} else {
			await api.del(path, { confirm: token });
			toast.success(t('settings.members.removed', { name: member.user.name }));
		}
		void members.refresh();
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
		<Pager items={members.data}>
			{#snippet children(pageItems: NonNullable<typeof members.data>)}
				<Table.Root>
					<Table.Header>
						<Table.Row>
							<Table.Head>{t('settings.members.col_member')}</Table.Head>
							<Table.Head class="w-48">{t('settings.members.col_role')}</Table.Head>
							<Table.Head class="w-40">{t('settings.members.col_since')}</Table.Head>
							{#if canWrite}
								<Table.Head class="w-28">
									<span class="sr-only">{t('settings.actions')}</span>
								</Table.Head>
							{/if}
						</Table.Row>
					</Table.Header>
					<Table.Body>
						{#each pageItems as m (m.user.id)}
							{@const self = m.user.id === selfId}
							<Table.Row>
								<Table.Cell>
									<div class="flex items-center gap-2">
										<span class="font-medium text-text-primary">{m.user.name}</span>
										{#if self}<Badge>{t('settings.you')}</Badge>{/if}
									</div>
									<div class="text-xs text-text-tertiary">{m.user.email}</div>
								</Table.Cell>
								<Table.Cell>
									{#if canWrite && !self}
										<NativeSelect
											value={m.role}
											options={roles}
											aria-label={t('settings.members.role_of', { name: m.user.name })}
											onchange={(e: Event & { currentTarget: HTMLSelectElement }) =>
												handleRole(m, e)}
										/>
									{:else}
										<span class="text-text-secondary">{t(`settings.role.${m.role}`)}</span>
									{/if}
								</Table.Cell>
								<Table.Cell class="text-text-tertiary">
									<TimeAgo ms={m.created} style="short" />
								</Table.Cell>
								{#if canWrite}
									<Table.Cell class="text-right">
										{#if !self}
											<Button size="sm" variant="ghost" onclick={() => handleRemove(m)}>
												{t('settings.members.remove')}
											</Button>
										{/if}
									</Table.Cell>
								{/if}
							</Table.Row>
						{/each}
					</Table.Body>
				</Table.Root>
			{/snippet}
		</Pager>
	</Card.Root>
{/if}

{#if pending && wsId}
	<ConfirmDialog
		bind:open
		title={pending.role
			? t('settings.members.role_title', { name: pending.member.user.name })
			: t('settings.members.remove_title', { name: pending.member.user.name })}
		description={pending.role
			? t('settings.members.role_text', {
					from: t(`settings.role.${pending.member.role}`),
					to: t(`settings.role.${pending.role}`)
				})
			: t('settings.members.remove_text')}
		confirmLabel={pending.role ? t('settings.members.change_role') : t('settings.members.remove')}
		tone={pending.role ? 'primary' : 'danger'}
		confirmAction={{
			action: pending.role ? 'member.update' : 'member.remove',
			target: `${wsId}:${pending.member.user.id}`
		}}
		scope="settings"
		onconfirm={handleConfirm}
	/>
{/if}
