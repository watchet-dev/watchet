<script lang="ts">
	// Plan or edit a window. Field errors of the hub come back inline, any other error as an alert.
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/http.js';
	import type { MaintenanceWindow } from '#lib/api/types/maintenance.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import Sheet from '#lib/components/common/Sheet.svelte';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import { changed } from '#lib/components/common/unsaved.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, fieldErrors, fieldMessage } from '#lib/utils/errors.js';
	import { userTz } from '#lib/utils/time.js';
	import PublicTextField from './PublicTextField.svelte';
	import ScopeField from './ScopeField.svelte';
	import WhenFields from './WhenFields.svelte';
	import { maintenanceActions } from './api.js';
	import {
		emptyForm,
		formFromWindow,
		REPEATS,
		toDraft,
		validate,
		type WindowForm
	} from './form.js';
	import { nextHour } from './format.js';

	type Props = {
		open: boolean;
		slug: string;
		window?: MaintenanceWindow | null;
		onsaved: (edited: boolean) => void;
	};
	let { open = $bindable(), slug, window: edited = null, onsaved }: Props = $props();

	const act = $derived(maintenanceActions(slug));
	const blank = () => {
		const zone = userTz() || Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
		return emptyForm(zone, nextHour(zone));
	};
	let form = $state<WindowForm>(blank());
	let initial = $state.raw<WindowForm>(blank());
	let errors = $state<Record<string, string>>({});
	let failure = $state<ApiError | null>(null);
	let busy = $state(false);
	let ridOf = requestIds();

	// Fills the form when the sheet opens; the polled list must not reset it while it is open.
	$effect(() => {
		if (!open) return;
		untrack(() => {
			errors = {};
			failure = null;
			ridOf = requestIds();
			form = edited ? formFromWindow(edited) : blank();
			initial = $state.snapshot(form);
		});
	});

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		if (busy) return;
		errors = Object.fromEntries(
			Object.entries(validate(form)).map(([k, code]) => [k, fieldMessage(code, '', 'maintenance')])
		);
		if (Object.keys(errors).length) return;
		busy = true;
		failure = null;
		try {
			const draft = toDraft(form);
			await (edited ? act.update(edited.id, draft) : act.create(draft, ridOf(draft)));
			open = false;
			onsaved(!!edited);
		} catch (e) {
			if (!(e instanceof ApiError)) throw e;
			if (e.code === 'validation') errors = fieldErrors(e, 'maintenance');
			else failure = e;
		} finally {
			busy = false;
		}
	}
</script>

<Sheet
	bind:open
	title={edited ? t('maintenance.form.edit_title') : t('maintenance.form.add_title')}
	dirty={changed(initial, form)}
	{busy}
>
	<form id="mw-form" class="flex flex-col gap-4" onsubmit={handleSubmit} novalidate>
		{#if failure}<Callout tone="danger">{errorMessage(failure, 'maintenance')}</Callout>{/if}
		<Field label={t('maintenance.form.name')} id="mw-name" error={errors.name}>
			<Input id="mw-name" maxlength={80} aria-invalid={!!errors.name} bind:value={form.name} />
		</Field>
		<Field label={t('maintenance.form.repeat')} id="mw-repeat" error={errors.repeat}>
			<SelectInput
				id="mw-repeat"
				options={REPEATS.map((r) => ({ value: r, label: t(`maintenance.repeat.${r}`) }))}
				bind:value={form.repeat}
			/>
		</Field>
		<WhenFields bind:form {errors} />
		<ScopeField {slug} bind:all={form.all} bind:items={form.items} error={errors.items} />
		<PublicTextField id="mw-public" error={errors.public_text} bind:value={form.public_text} />
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" onclick={close}>{t('common.cancel')}</Button>
		<Button type="submit" form="mw-form" disabled={busy}>
			{edited ? t('common.save') : t('maintenance.add')}
		</Button>
	{/snippet}
</Sheet>
