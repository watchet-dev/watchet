<script lang="ts">
	// Members of a workspace (routes 22-24): role change and removal for developers and admins,
	// read-only for observers. Nobody changes their own membership here (S0-MEM-1).
	import Users from '@lucide/svelte/icons/users';
	import { all, api, ws } from '#lib/api/http.js';
	import { poll } from '#lib/api/poll.svelte.js';
	import type { Member, Role } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import Badge from './Badge.svelte';
	import Button from './Button.svelte';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import Empty from './Empty.svelte';
	import ErrorCallout from './ErrorCallout.svelte';
	import NativeSelect from './NativeSelect.svelte';
	import Skeleton from './Skeleton.svelte';
	import { dateTime, relTime } from './format.js';
	import { card, td, th } from './table.js';
	import { toast } from './toast.svelte.js';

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
	<Skeleton />
{:else if members.error && !members.data}
	<ErrorCallout error={members.error} onretry={members.refresh} />
{:else if members.data && members.data.length === 0}
	<div class={card}><Empty icon={Users} title={t('settings.members.empty')} /></div>
{:else if members.data}
	<div class={card}>
		<table class="w-full border-collapse">
			<thead>
				<tr>
					<th class={th}>{t('settings.members.col_member')}</th>
					<th class="{th} w-48">{t('settings.members.col_role')}</th>
					<th class="{th} w-40">{t('settings.members.col_since')}</th>
					{#if canWrite}<th class="{th} w-28">
							<span class="sr-only">{t('settings.actions')}</span>
						</th>{/if}
				</tr>
			</thead>
			<tbody>
				{#each members.data as m (m.user.id)}
					{@const self = m.user.id === selfId}
					<tr class="group hover:bg-fill-hover">
						<td class={td}>
							<div class="flex items-center gap-2">
								<span class="font-medium text-text-primary">{m.user.name}</span>
								{#if self}<Badge>{t('settings.you')}</Badge>{/if}
							</div>
							<div class="text-xs text-text-tertiary">{m.user.email}</div>
						</td>
						<td class={td}>
							{#if canWrite && !self}
								<NativeSelect
									value={m.role}
									options={roles}
									aria-label={t('settings.members.role_of', { name: m.user.name })}
									onchange={(e: Event & { currentTarget: HTMLSelectElement }) => handleRole(m, e)}
								/>
							{:else}
								<span class="text-text-secondary">{t(`settings.role.${m.role}`)}</span>
							{/if}
						</td>
						<td class="{td} text-text-tertiary" title={dateTime(m.created)}>
							{relTime(m.created)}
						</td>
						{#if canWrite}
							<td class="{td} text-right">
								{#if !self}
									<Button size="sm" variant="ghost" onclick={() => handleRemove(m)}>
										{t('settings.members.remove')}
									</Button>
								{/if}
							</td>
						{/if}
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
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
		onconfirm={handleConfirm}
	/>
{/if}
