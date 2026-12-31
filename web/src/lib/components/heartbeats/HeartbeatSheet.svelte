<script lang="ts">
	// Add/edit heartbeat sheet. Field errors come inline from a 400 `validation`; any other error
	// (quota, rate limit) shows as an alert. Editing starts from the heartbeat the page already holds.
	import { untrack } from 'svelte';
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import { ApiError } from '#lib/api/http.js';
	import type { Heartbeat } from '#lib/api/types/heartbeats.js';
	import Field from '#lib/components/common/Field.svelte';
	import GroupSelect from '#lib/components/groups/GroupSelect.svelte';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import CloseConfirm from '#lib/components/common/CloseConfirm.svelte';
	import { CloseGuard } from '#lib/components/common/closeGuard.svelte.js';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { errorMessage, fieldErrors, fieldMessage } from '#lib/utils/errors.js';
	import { userTz } from '#lib/utils/time.js';
	import ScheduleFields from './ScheduleFields.svelte';
	import { heartbeatActions } from './api.js';
	import { emptyForm, formFromHeartbeat, toDraft, validate, type HeartbeatForm } from './form.js';

	type Props = {
		open: boolean;
		slug: string;
		heartbeat?: Heartbeat | null;
		onsaved: (h: Heartbeat) => void;
	};
	let { open = $bindable(), slug, heartbeat = null, onsaved }: Props = $props();

	const act = $derived(heartbeatActions(slug));
	const zone = () => userTz() || Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
	let form = $state<HeartbeatForm>(emptyForm('UTC'));
	let initial = $state.raw<HeartbeatForm>(emptyForm('UTC'));
	let errors = $state<Record<string, string>>({});
	let alert = $state<ApiError | null>(null);
	let saving = $state(false);
	let ridOf = requestIds();

	// Fills the form when the sheet opens; the polled heartbeat must not reset it while it is open.
	$effect(() => {
		if (!open) return;
		untrack(() => {
			errors = {};
			alert = null;
			ridOf = requestIds();
			form = heartbeat ? formFromHeartbeat(heartbeat, zone()) : emptyForm(zone());
			initial = $state.snapshot(form);
		});
	});

	const dirty = $derived(changed(initial, form));
	const guard = new CloseGuard(
		() => dirty,
		(v) => (open = v)
	);

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		const local = validate(form);
		errors = Object.fromEntries(
			Object.entries(local).map(([k, v]) => [k, fieldMessage(v, '', 'heartbeats')])
		);
		if (Object.keys(local).length) return;
		saving = true;
		alert = null;
		try {
			const draft = toDraft(form);
			const h = heartbeat
				? await act.update(heartbeat.id, draft)
				: await act.create(draft, ridOf(draft));
			open = false;
			onsaved(h);
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			if (e.code === 'validation') errors = fieldErrors(e, 'heartbeats');
			else alert = e;
		} finally {
			saving = false;
		}
	}
</script>

<Sheet.Root bind:open={() => open, guard.set}>
	<Sheet.Content
		class="w-[35rem] gap-0 sm:max-w-[35rem]"
		interactOutsideBehavior={saving ? 'ignore' : 'close'}
		escapeKeydownBehavior={saving ? 'ignore' : 'close'}
	>
		<Sheet.Header class="border-b border-line px-6 py-4">
			<Sheet.Title>
				{heartbeat ? t('heartbeats.form.edit_title') : t('heartbeats.form.add_title')}
			</Sheet.Title>
		</Sheet.Header>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={handleSubmit} novalidate>
			<div class="flex flex-1 flex-col gap-4 overflow-y-auto px-6 py-5">
				{#if alert}
					<Alert.Root variant="destructive">
						<CircleAlert />
						<Alert.Description>{errorMessage(alert, 'heartbeats')}</Alert.Description>
					</Alert.Root>
				{/if}
				<Field
					label={t('heartbeats.form.name')}
					id="hb-name"
					help={t('heartbeats.form.name_help')}
					error={errors.name}
				>
					<Input id="hb-name" aria-invalid={!!errors.name} maxlength={80} bind:value={form.name} />
				</Field>
				<GroupSelect {slug} bind:value={form.group_id} error={errors.group_id} />
				<ScheduleFields bind:form {errors} />
			</div>
			<Sheet.Footer class="flex-row items-center justify-end border-t border-line px-6 py-4">
				<Button variant="ghost" disabled={saving} onclick={guard.request}>
					{t('common.cancel')}
				</Button>
				<Button type="submit" disabled={saving}>
					{heartbeat ? t('common.save') : t('heartbeats.add')}
				</Button>
			</Sheet.Footer>
		</form>
	</Sheet.Content>
	<CloseConfirm bind:open={guard.asking} onclose={guard.discard} />
</Sheet.Root>
