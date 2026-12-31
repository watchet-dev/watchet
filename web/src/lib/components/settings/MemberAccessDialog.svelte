<script lang="ts">
	// Changes a member's role and permission keys (S6-PERM-4). The actor's own keys bound what
	// can change; the password, and the code with two-factor sign-in on, confirm the change
	// (member.update, S18-CNF-1).
	import { untrack } from 'svelte';
	import { api, ws } from '#lib/api/http.js';
	import type { Member, Permission, Role } from '#lib/api/types/core.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import { withConfirm } from '#lib/components/common/confirm.js';
	import { needsCode } from '#lib/components/common/twofactor.js';
	import { toast } from '#lib/components/common/toast.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import PermissionPicker from './PermissionPicker.svelte';
	import { inviteDefaults } from './permissions.js';

	type Props = {
		open: boolean;
		slug: string;
		wsId: string;
		member: Member;
		mine: Permission[];
		onsaved: () => void;
	};
	let { open = $bindable(), slug, wsId, member, mine, onsaved }: Props = $props();

	let role = $state<Role>('developer');
	let keys = $state<Permission[]>([]);
	let password = $state('');
	let code = $state('');
	const withCode = $derived(needsCode('member.update', auth.me?.user.totp ?? false));
	let errors = $state<Record<string, string>>({});
	let message = $state<string>();
	let busy = $state(false);
	let initial = $state.raw<{ role: Role; keys: Permission[] }>({ role: 'developer', keys: [] });
	// Keys compare as a set: a key turned off and on again comes back in the picker's order. The
	// password and the code are cheap to retype and do not count as unsaved input.
	const dirty = $derived(changed(initial, { role, keys: [...keys].sort() }));

	$effect(() => {
		if (!open) return;
		// Only an opening fills the form: /me and the member list reload while it is filled in.
		untrack(() => {
			role = member.role;
			const k = member.role === 'developer' ? [...member.permissions] : inviteDefaults(mine);
			keys = k;
			initial = { role: member.role, keys: [...k].sort() };
			password = code = '';
			errors = {};
			message = undefined;
		});
	});

	const roles = $derived([
		{ value: 'developer', label: t('settings.role.developer') },
		{ value: 'observer', label: t('settings.role.observer') }
	]);

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		errors = {};
		message = undefined;
		const body = role === 'developer' ? { role, permissions: keys } : { role };
		const r = await withConfirm(
			password,
			'member.update',
			`${wsId}:${member.user.id}`,
			async (token) => {
				await api.patch<Member>(ws(slug, `/members/${encodeURIComponent(member.user.id)}`), body, {
					confirm: token
				});
			},
			'settings',
			withCode ? code : ''
		);
		busy = false;
		if (r.ok) {
			toast.success(t('settings.members.role_changed', { name: member.user.name }));
			onsaved();
			open = false;
		} else {
			errors = {
				...r.fields,
				...(r.password ? { password: r.password } : {}),
				...(r.code ? { code: r.code } : {})
			};
			message = r.message;
		}
	}
</script>

<Modal
	bind:open
	title={t('settings.members.access_title', { name: member.user.name })}
	{busy}
	{dirty}
>
	<form id="access-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
		<Field
			id="access-role"
			label={t('settings.invites.role')}
			help={t('settings.role.help')}
			error={errors.role}
		>
			<SelectInput
				id="access-role"
				bind:value={() => role, (v: string) => (role = v === 'observer' ? 'observer' : 'developer')}
				options={roles}
			/>
		</Field>
		{#if role === 'developer'}
			<PermissionPicker bind:value={keys} allowed={mine} />
		{/if}
		<PasswordField bind:value={password} error={errors.password} />
		{#if withCode}<CodeField bind:value={code} error={errors.code} />{/if}
		{#if message}<Callout tone="danger">{message}</Callout>{/if}
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" disabled={busy} onclick={close}>
			{t('common.cancel')}
		</Button>
		<Button
			type="submit"
			form="access-form"
			loading={busy}
			disabled={!password || (withCode && !code.trim())}
		>
			{t('settings.members.save')}
		</Button>
	{/snippet}
</Modal>
