<script lang="ts">
	// Limits of a workspace (GET/PATCH /workspaces/{id}/limits, S1-API-8): its quotas and whether its
	// checks may reach private targets. The PATCH needs a confirm token, so the password is asked here.
	import { api } from '#lib/api/http.js';
	import type { Workspace, WorkspaceLimits } from '#lib/api/types/admin.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Modal from '#lib/components/common/Modal.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import PasswordField from '#lib/components/common/PasswordField.svelte';
	import Skeleton from '#lib/components/common/Skeleton.svelte';
	import { withConfirm } from '#lib/components/common/confirm.js';
	import { toast } from '#lib/components/common/toast.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage } from '#lib/utils/errors.js';
	import LimitsFields from './LimitsFields.svelte';
	import {
		draftOfLimits,
		invalidLimits,
		limitMax,
		limitsPatch,
		type LimitsDraft
	} from './limits.js';

	type Props = {
		open: boolean;
		workspace: Workspace;
		onsaved?: (limits: WorkspaceLimits) => void;
	};
	let { open = $bindable(), workspace, onsaved }: Props = $props();

	let current = $state<WorkspaceLimits | null>(null);
	let draft = $state<LimitsDraft>({
		limits: {},
		allow_private_targets: false,
		allow_hub_storage: false
	});
	let password = $state('');
	let pwError = $state<string>();
	let serverErrors = $state<Record<string, string>>({});
	let message = $state<string>();
	let busy = $state(false);

	const path = $derived(`/workspaces/${encodeURIComponent(workspace.id)}/limits`);

	$effect(() => {
		if (!open) return;
		current = null;
		password = '';
		pwError = message = undefined;
		serverErrors = {};
		api.get<WorkspaceLimits>(path).then(
			(l) => {
				current = l;
				draft = draftOfLimits(l);
			},
			(e: unknown) => (message = errorMessage(e, 'settings'))
		);
	});

	const errors = $derived({
		...Object.fromEntries(
			invalidLimits(draft).map((n) => [n, t('admin.ws.limit_invalid', { max: limitMax(n) })])
		),
		...serverErrors
	});
	const patch = $derived(current ? limitsPatch(current, draft) : {});
	// The password is cheap to retype and does not count as unsaved input.
	const dirty = $derived(current !== null && changed(draftOfLimits(current), draft));
	const ready = $derived(
		Object.keys(patch).length > 0 && invalidLimits(draft).length === 0 && password.length > 0
	);

	async function handleSubmit(e: SubmitEvent) {
		e.preventDefault();
		if (!ready || busy) return;
		busy = true;
		pwError = message = undefined;
		serverErrors = {};
		const r = await withConfirm(
			password,
			'workspace.limits',
			workspace.id,
			async (token) => {
				onsaved?.(await api.patch<WorkspaceLimits>(path, patch, { confirm: token }));
			},
			'settings'
		);
		busy = false;
		if (r.ok) {
			toast.success(t('admin.ws.limits_saved', { name: workspace.name }));
			open = false;
			return;
		}
		pwError = r.password;
		// Field errors come as "limits.<name>"; an unknown quota is reported on "limits" itself.
		serverErrors = Object.fromEntries(
			Object.entries(r.fields).map(([k, v]) => [k.replace('limits.', ''), v])
		);
		message = r.message ?? r.fields.limits;
	}
</script>

<Modal
	bind:open
	size="lg"
	title={t('admin.ws.limits_title', { name: workspace.name })}
	description={t('admin.ws.limits_text')}
	{busy}
	{dirty}
>
	<form id="limits-form" class="flex flex-col gap-4" onsubmit={handleSubmit}>
		{#if current}
			<LimitsFields {current} bind:draft {errors} />
			<PasswordField bind:value={password} error={pwError} />
		{:else if !message}
			<Skeleton rows={3} height={56} />
		{/if}
		{#if message}<Callout tone="danger">{message}</Callout>{/if}
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" disabled={busy} onclick={close}>
			{t('common.cancel')}
		</Button>
		<Button type="submit" form="limits-form" loading={busy} disabled={!ready}>
			{t('common.save')}
		</Button>
	{/snippet}
</Modal>
