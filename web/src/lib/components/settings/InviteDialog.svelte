<script lang="ts">
	// Creates an invite and shows its one-time link (S0-INV-1, S6-INV-1). A workspace invite takes a
	// role and permission keys; a hub admin's new-workspace and ownership invites take an email only.
	// Every kind needs a confirm token, so the password is asked here.
	import { untrack } from 'svelte';
	import { api, ws } from '#lib/api/http.js';
	import type { Permission } from '#lib/api/types/core.js';
	import type { InviteCreated, InviteMode } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import { withConfirm } from '#lib/components/common/confirm.js';
	import { needsCode } from '#lib/components/common/twofactor.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import { formatDateTime } from '#lib/utils/time.js';
	import PermissionPicker from './PermissionPicker.svelte';
	import { inviteDefaults } from './permissions.js';

	type Props = { open: boolean; mode: InviteMode; oncreated: () => void };
	let { open = $bindable(), mode, oncreated }: Props = $props();

	let email = $state('');
	let role = $state('developer');
	let keys = $state<Permission[]>([]);
	let password = $state('');
	let code = $state('');
	let errors = $state<Record<string, string>>({});
	let message = $state<string>();
	let busy = $state(false);
	let created = $state<InviteCreated | null>(null);
	let initial = $state.raw({ email: '', role: 'developer', keys: [] as Permission[] });
	// The password and the code are cheap to retype and do not count as unsaved input.
	const dirty = $derived(!created && changed(initial, { email, role, keys }));

	$effect(() => {
		if (!open) return;
		// Only an opening fills the form: `mode` holds the permissions of /me, which a code error reloads.
		untrack(() => {
			email = password = code = '';
			role = 'developer';
			const k = mode.kind === 'workspace' ? inviteDefaults(mode.mine) : [];
			keys = k;
			initial = { email: '', role: 'developer', keys: [...k] };
			errors = {};
			message = undefined;
			created = null;
		});
	});

	const roles = $derived([
		{ value: 'developer', label: t('settings.role.developer') },
		{ value: 'observer', label: t('settings.role.observer') }
	]);

	const request = $derived.by(() => {
		switch (mode.kind) {
			case 'workspace':
				return {
					action: 'invite.create',
					target: mode.id,
					path: ws(mode.slug, '/invites'),
					body: role === 'developer' ? { role, permissions: keys } : { role }
				};
			case 'new_workspace':
				return {
					action: 'workspace_invite.create',
					target: 'hub',
					path: '/workspace-invites',
					body: {}
				};
			default:
				return {
					action: 'ownership_invite.create',
					target: mode.id,
					path: `/workspaces/${encodeURIComponent(mode.id)}/ownership-invite`,
					body: {}
				};
		}
	});
	const withCode = $derived(needsCode(request.action, auth.me?.user.totp ?? false));

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		errors = {};
		message = undefined;
		const { action, target, path, body } = request;
		const r = await withConfirm(
			password,
			action,
			target,
			async (token) => {
				created = await api.post<InviteCreated>(
					path,
					{ email: email.trim(), ...body },
					{ confirm: token }
				);
			},
			'settings',
			withCode ? code : ''
		);
		busy = false;
		if (r.ok) oncreated();
		else {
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
	title={t(`settings.invites.title.${mode.kind}`, {
		name: mode.kind === 'ownership' ? mode.name : ''
	})}
	description={created ? undefined : t(`settings.invites.text.${mode.kind}`)}
	{busy}
	{dirty}
	held={!!created}
>
	{#if created}
		<div class="flex flex-col gap-4">
			<Callout tone="warning">{t('settings.invites.link_once')}</Callout>
			<CodeBlock code={created.link} />
			<p class="text-[0.8125rem] text-text-secondary">
				{t('settings.invites.link_for', {
					email: created.invite.email,
					date: formatDateTime(created.expires_ms)
				})}
			</p>
		</div>
	{:else}
		<form id="invite-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
			<Field id="invite-email" label={t('settings.invites.email')} error={errors.email}>
				<Input
					id="invite-email"
					type="email"
					autocomplete="off"
					bind:value={email}
					aria-invalid={errors.email ? 'true' : undefined}
					aria-describedby={errors.email ? 'invite-email-error' : undefined}
				/>
			</Field>
			{#if mode.kind === 'workspace'}
				<Field
					id="invite-role"
					label={t('settings.invites.role')}
					help={t('settings.role.help')}
					error={errors.role}
				>
					<SelectInput id="invite-role" bind:value={role} options={roles} />
				</Field>
				{#if role === 'developer'}
					<PermissionPicker bind:value={keys} allowed={mode.mine} />
				{/if}
			{/if}
			<PasswordField bind:value={password} error={errors.password} />
			{#if withCode}<CodeField bind:value={code} error={errors.code} />{/if}
			{#if message}<Callout tone="danger">{message}</Callout>{/if}
		</form>
	{/if}
	{#snippet footer(close)}
		{#if created}
			<Button onclick={() => (open = false)}>{t('common.done')}</Button>
		{:else}
			<Button variant="ghost" disabled={busy} onclick={close}>
				{t('common.cancel')}
			</Button>
			<Button
				type="submit"
				form="invite-form"
				loading={busy}
				disabled={!email.trim() || !password || (withCode && !code.trim())}
			>
				{t('settings.invites.create')}
			</Button>
		{/if}
	{/snippet}
</Modal>
