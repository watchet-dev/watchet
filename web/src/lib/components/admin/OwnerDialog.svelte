<script lang="ts">
	// A hub admin hands a workspace to one of its members (S6-ADM-3). Hub admins cannot be chosen:
	// the hub refuses them, and the workspace members get a mandatory notice.
	import { all, api, ws } from '#lib/api/http.js';
	import type { Member, Workspace } from '#lib/api/types/core.js';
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
	import { toast } from '#lib/components/common/toast.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import { auth } from '#lib/stores/auth.svelte.js';

	type Props = { open: boolean; workspace: Workspace; onsaved: () => void };
	let { open = $bindable(), workspace, onsaved }: Props = $props();

	let members = $state<Member[]>([]);
	let target = $state('');
	let password = $state('');
	// workspace.owner needs the authenticator code too (S18-CNF-1).
	let code = $state('');
	const withCode = $derived(auth.me?.user.totp ?? false);
	let errors = $state<Record<string, string>>({});
	let message = $state<string>();
	let busy = $state(false);

	$effect(() => {
		if (!open) return;
		target = password = code = '';
		errors = {};
		message = undefined;
		members = [];
		all<Member>(ws(workspace.slug, '/members'))
			.then((rows) => {
				members = rows.filter((m) => m.role !== 'owner');
				target = members[0]?.user.id ?? '';
			})
			.catch((e: unknown) => (message = errorMessage(e, 'settings')));
	});

	// The password and the code are cheap to retype and do not count as unsaved input.
	const dirty = $derived(changed(members[0]?.user.id ?? '', target));
	const options = $derived(
		members.map((m) => ({ value: m.user.id, label: `${m.user.name} (${m.user.email})` }))
	);

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy || !target) return;
		busy = true;
		errors = {};
		message = undefined;
		const r = await withConfirm(
			password,
			'workspace.owner',
			workspace.id,
			async (token) => {
				await api.post<Member>(
					`/workspaces/${encodeURIComponent(workspace.id)}/owner`,
					{ user_id: target },
					{ confirm: token }
				);
			},
			'settings',
			withCode ? code : ''
		);
		busy = false;
		if (r.ok) {
			toast.success(t('admin.ws.owner_done', { name: workspace.name }));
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
	title={t('admin.ws.owner_title', { name: workspace.name })}
	description={t('admin.ws.owner_text')}
	{busy}
	{dirty}
>
	<form id="owner-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
		{#if options.length}
			<Field id="owner-target" label={t('admin.ws.owner_member')} error={errors.user_id}>
				<SelectInput id="owner-target" bind:value={target} {options} />
			</Field>
		{:else}
			<Callout>{t('admin.ws.owner_none')}</Callout>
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
			form="owner-form"
			loading={busy}
			disabled={!password || !target || (withCode && !code.trim())}
		>
			{t('admin.ws.owner_submit')}
		</Button>
	{/snippet}
</Modal>
