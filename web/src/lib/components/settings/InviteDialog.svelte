<script lang="ts">
	// Creates an invite and shows its one-time link (S0-INV-1). Workspace invites take a role;
	// hub invites (admin) do not. Both need a confirm token, so the password is asked here.
	import { api, ws } from '#lib/api/http.js';
	import type { InviteCreated } from '#lib/api/types/settings.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import NativeSelect from '#lib/components/common/NativeSelect.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import { withConfirm } from '#lib/components/common/confirm.js';
	import { formatDateTime } from '#lib/utils/time.js';

	type Props = {
		open: boolean;
		/** Workspace slug and id; omitted for a hub (admin) invite. */
		workspace?: { slug: string; id: string };
		oncreated: () => void;
	};
	let { open = $bindable(), workspace, oncreated }: Props = $props();

	let email = $state('');
	let role = $state('developer');
	let password = $state('');
	let errors = $state<Record<string, string>>({});
	let message = $state<string>();
	let busy = $state(false);
	let created = $state<InviteCreated | null>(null);

	$effect(() => {
		if (open) {
			email = password = '';
			role = 'developer';
			errors = {};
			message = undefined;
			created = null;
		}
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
		const r = await withConfirm(
			password,
			workspace ? 'invite.create' : 'hub_invite.create',
			workspace ? workspace.id : 'hub',
			async (token) => {
				created = workspace
					? await api.post<InviteCreated>(
							ws(workspace.slug, '/invites'),
							{ email: email.trim(), role },
							{ confirm: token }
						)
					: await api.post<InviteCreated>('/invites', { email: email.trim() }, { confirm: token });
			},
			'settings'
		);
		busy = false;
		if (r.ok) oncreated();
		else {
			errors = { ...r.fields, ...(r.password ? { password: r.password } : {}) };
			message = r.message;
		}
	}
</script>

<Modal
	bind:open
	title={workspace ? t('settings.invites.create_title') : t('admin.users.invite_title')}
	description={created
		? undefined
		: workspace
			? t('settings.invites.create_text')
			: t('admin.users.invite_text')}
	{busy}
>
	{#if created}
		<div class="flex flex-col gap-4">
			<Callout tone="warning">{t('settings.invites.link_once')}</Callout>
			<CodeBlock code={created.link} />
			<p class="text-[13px] text-text-secondary">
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
			{#if workspace}
				<Field
					id="invite-role"
					label={t('settings.invites.role')}
					help={t('settings.role.help')}
					error={errors.role}
				>
					<NativeSelect id="invite-role" bind:value={role} options={roles} />
				</Field>
			{/if}
			<PasswordField bind:value={password} error={errors.password} />
			{#if message}<Callout tone="danger">{message}</Callout>{/if}
		</form>
	{/if}
	{#snippet footer()}
		{#if created}
			<Button onclick={() => (open = false)}>{t('common.done')}</Button>
		{:else}
			<Button variant="ghost" disabled={busy} onclick={() => (open = false)}>
				{t('common.cancel')}
			</Button>
			<Button type="submit" form="invite-form" loading={busy} disabled={!email.trim() || !password}>
				{t('settings.invites.create')}
			</Button>
		{/if}
	{/snippet}
</Modal>
