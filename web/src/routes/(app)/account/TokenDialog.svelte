<script lang="ts">
	// Creates an API token and shows its secret once (S26-TOK-1, S26-UI-1). The token reads what its
	// owner sees in one workspace and changes only what is ticked here.
	import { untrack } from 'svelte';
	import { api } from '#lib/api/http.js';
	import type { ApiTokenBody, ApiTokenCreated } from '#lib/api/types/account.js';
	import type { Me, Permission } from '#lib/api/types/core.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { auth } from '#lib/stores/auth.svelte.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import CheckboxField from '#lib/components/common/CheckboxField.svelte';
	import CodeBlock from '#lib/components/common/CodeBlock.svelte';
	import CopyButton from '#lib/components/common/CopyButton.svelte';
	import CodeField from '#lib/components/common/CodeField.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';
	import { withConfirm } from '#lib/components/common/confirm.js';
	import { needsCode } from '#lib/components/common/twofactor.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { toggle } from '#lib/components/settings/permissions.js';
	import {
		connectCommand,
		TOKEN_PERMISSIONS,
		tryCommand
	} from '#lib/components/settings/tokens.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';

	type Props = { open: boolean; memberships: Me['memberships']; oncreated: () => void };
	let { open = $bindable(), memberships, oncreated }: Props = $props();

	const LIFETIMES = ['30', '90', '365', ''];
	const blank = () => ({
		name: '',
		workspace: memberships[0]?.workspace.id ?? '',
		days: '90',
		keys: [] as Permission[],
		canDelete: false
	});

	let form = $state(blank());
	let initial = $state.raw(blank());
	let password = $state('');
	let code = $state('');
	let errors = $state<Record<string, string>>({});
	let message = $state<string>();
	let busy = $state(false);
	let created = $state<ApiTokenCreated | null>(null);

	$effect(() => {
		if (!open) return;
		// Only an opening fills the form: /me reloads after a code error.
		untrack(() => {
			form = blank();
			initial = blank();
			password = code = '';
			errors = {};
			message = undefined;
			created = null;
		});
	});

	// The password and the code are cheap to retype and do not count as unsaved input.
	const dirty = $derived(!created && changed(initial, form));
	const member = $derived(memberships.find((m) => m.workspace.id === form.workspace));
	const allowed = $derived(
		TOKEN_PERMISSIONS.filter((k) => member?.permissions.includes(k) ?? false)
	);
	// Another workspace may give the user fewer permissions than the one the boxes were ticked for.
	const keys = $derived(form.keys.filter((k) => allowed.includes(k)));
	const withCode = $derived(needsCode('token.create', auth.me?.user.totp ?? false));

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return;
		busy = true;
		errors = {};
		message = undefined;
		const body: ApiTokenBody = {
			workspace_id: form.workspace,
			name: form.name.trim(),
			permissions: keys,
			can_delete: keys.length > 0 && form.canDelete,
			expires_days: form.days ? Number(form.days) : null
		};
		const r = await withConfirm(
			password,
			'token.create',
			form.workspace,
			async (token) => {
				created = await api.post<ApiTokenCreated>('/account/tokens', body, { confirm: token });
			},
			'account',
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
			message = r.message ?? r.fields.permissions;
		}
	}
</script>

<Modal
	bind:open
	title={t(created ? 'account.tokens.created_title' : 'account.tokens.create_title')}
	description={created ? undefined : t('account.tokens.create_text')}
	{busy}
	{dirty}
	held={!!created}
	size={created ? 'lg' : 'md'}
>
	{#if created}
		<div class="flex flex-col gap-4">
			<Callout tone="warning">{t('account.tokens.once')}</Callout>
			<div class="flex flex-col items-start gap-2">
				<CodeBlock class="w-full" code={created.secret} />
				<CopyButton text={created.secret} label={t('account.tokens.copy')} />
			</div>
			<div class="flex flex-col gap-1.5">
				<p class="text-[0.8125rem] text-text-secondary">{t('account.tokens.try')}</p>
				<CodeBlock
					code={tryCommand(window.location.origin, created.token.workspace.slug, created.secret)}
				/>
			</div>
			<div class="flex flex-col gap-1.5">
				<p class="text-[0.8125rem] text-text-secondary">{t('account.tokens.connect')}</p>
				<CodeBlock code={connectCommand(window.location.origin, created.secret)} />
			</div>
		</div>
	{:else}
		<form id="token-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
			<Field
				id="token-name"
				label={t('account.tokens.name')}
				help={t('account.tokens.name_help')}
				error={errors.name}
			>
				<Input
					id="token-name"
					maxlength={80}
					autocomplete="off"
					bind:value={form.name}
					aria-invalid={errors.name ? 'true' : undefined}
					aria-describedby={errors.name ? 'token-name-error' : undefined}
				/>
			</Field>
			<div class="grid grid-cols-2 gap-4">
				<Field id="token-workspace" label={t('account.tokens.workspace')}>
					<SelectInput
						id="token-workspace"
						bind:value={form.workspace}
						options={memberships.map((m) => ({ value: m.workspace.id, label: m.workspace.name }))}
						disabled={memberships.length < 2}
					/>
				</Field>
				<Field id="token-days" label={t('account.tokens.lifetime')} error={errors.expires_days}>
					<SelectInput
						id="token-days"
						bind:value={form.days}
						options={LIFETIMES.map((d) => ({
							value: d,
							label: d ? t('account.tokens.days', { n: d }) : t('account.tokens.forever')
						}))}
					/>
				</Field>
			</div>
			<fieldset class="flex flex-col gap-2.5">
				<legend class="mb-1 text-sm font-medium text-text-primary">
					{t('account.tokens.rights')}
				</legend>
				<p class="text-xs text-text-tertiary">
					{t(allowed.length ? 'account.tokens.rights_text' : 'account.tokens.reads_only')}
				</p>
				{#each allowed as key (key)}
					<CheckboxField
						bind:checked={
							() => form.keys.includes(key),
							(on: boolean) => (form.keys = toggle(form.keys, key, on))
						}
						label={t(`account.tokens.perm.${key}`)}
					/>
				{/each}
			</fieldset>
			{#if allowed.length}
				<SwitchField
					bind:checked={form.canDelete}
					label={t('account.tokens.delete')}
					hint={t('account.tokens.delete_hint')}
					disabled={keys.length === 0}
				/>
			{/if}
			<PasswordField bind:value={password} error={errors.password} />
			{#if withCode}<CodeField bind:value={code} error={errors.code} />{/if}
			{#if message}<Callout tone="danger">{message}</Callout>{/if}
		</form>
	{/if}
	{#snippet footer(close)}
		{#if created}
			<Button variant="outline" onclick={() => (open = false)}>{t('common.done')}</Button>
		{:else}
			<Button variant="ghost" disabled={busy} onclick={close}>{t('common.cancel')}</Button>
			<Button
				type="submit"
				form="token-form"
				loading={busy}
				disabled={!form.name.trim() || !password || (withCode && !code.trim())}
			>
				{t('account.tokens.create')}
			</Button>
		{/if}
	{/snippet}
</Modal>
