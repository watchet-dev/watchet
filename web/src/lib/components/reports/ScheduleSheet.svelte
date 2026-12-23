<script lang="ts">
	// Make or edit a report schedule. Field errors of the hub come back inline, any other error as an alert.
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/http.js';
	import type { ReportSchedule } from '#lib/api/types/reports.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import Segmented from '#lib/components/common/Segmented.svelte';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import Sheet from '#lib/components/common/Sheet.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import ZoneInput from '#lib/components/common/ZoneInput.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { i18n, t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, fieldErrors, fieldMessage } from '#lib/utils/errors.js';
	import { reportActions } from './api.js';
	import CheckList from './CheckList.svelte';
	import { emptySchedule, formFromSchedule, toDraft, validate, type ScheduleForm } from './form.js';
	import type { ReportOptions } from './options.svelte.js';
	import ScopeFields from './ScopeFields.svelte';

	type Props = {
		open: boolean;
		slug: string;
		zone: string;
		schedule?: ReportSchedule | null;
		options: ReportOptions;
		onsaved: (edited: boolean) => void;
	};
	let {
		open = $bindable(),
		slug,
		zone,
		schedule: edited = null,
		options,
		onsaved
	}: Props = $props();

	const act = $derived(reportActions(slug));
	const blank = () => emptySchedule(zone, i18n.lang);
	let form = $state<ScheduleForm>(blank());
	let initial = $state.raw<ScheduleForm>(blank());
	let errors = $state<Record<string, string>>({});
	let failure = $state<ApiError | null>(null);
	let busy = $state(false);
	let ridOf = requestIds();
	const hours = Array.from({ length: 24 }, (_, h) => ({
		value: String(h),
		label: `${String(h).padStart(2, '0')}:00`
	}));

	$effect(() => {
		if (!open) return;
		untrack(() => {
			errors = {};
			failure = null;
			ridOf = requestIds();
			form = edited ? formFromSchedule(edited) : blank();
			initial = $state.snapshot(form);
		});
	});

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		if (busy) return;
		errors = Object.fromEntries(
			Object.entries(validate(form)).map(([k, code]) => [k, fieldMessage(code, '', 'reports')])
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
			if (e.code === 'validation') errors = fieldErrors(e, 'reports');
			else failure = e;
		} finally {
			busy = false;
		}
	}
</script>

<Sheet
	bind:open
	title={edited ? t('reports.form.edit_title') : t('reports.form.add_title')}
	description={t('reports.form.text')}
	dirty={changed(initial, form)}
	{busy}
>
	<form id="rs-form" class="flex flex-col gap-4" onsubmit={handleSubmit} novalidate>
		{#if failure}<Callout tone="danger">{errorMessage(failure, 'reports')}</Callout>{/if}
		<Field label={t('reports.form.name')} id="rs-name" error={errors.name}>
			<Input id="rs-name" maxlength={80} aria-invalid={!!errors.name} bind:value={form.name} />
		</Field>
		<ScopeFields id="rs" bind:value={form} {options} {errors} />
		<Field label={t('reports.form.period')} help={t(`reports.form.period_help.${form.period}`)}>
			<Segmented
				label={t('reports.form.period')}
				items={[
					{ id: 'month', label: t('reports.period.month') },
					{ id: 'week', label: t('reports.period.week') }
				]}
				bind:value={() => form.period, (v) => (form.period = v === 'week' ? 'week' : 'month')}
			/>
		</Field>
		<div class="grid gap-4 sm:grid-cols-2">
			<Field label={t('reports.form.hour')} id="rs-hour" error={errors.hour}>
				<SelectInput id="rs-hour" options={hours} bind:value={form.hour} />
			</Field>
			<Field label={t('reports.form.time_zone')} id="rs-tz" error={errors.time_zone}>
				<ZoneInput id="rs-tz" invalid={!!errors.time_zone} bind:value={form.time_zone} />
			</Field>
		</div>
		<Field label={t('reports.form.form')} help={t(`reports.form.form_help.${form.form}`)}>
			<Segmented
				label={t('reports.form.form')}
				items={[
					{ id: 'full', label: t('reports.form.full') },
					{ id: 'summary', label: t('reports.form.summary') }
				]}
				bind:value={() => form.form, (v) => (form.form = v === 'summary' ? 'summary' : 'full')}
			/>
		</Field>
		<Field label={t('reports.form.lang')} error={errors.lang}>
			<Segmented
				label={t('reports.form.lang')}
				items={[
					{ id: 'en', label: 'English' },
					{ id: 'ru', label: 'Русский' }
				]}
				bind:value={() => form.lang, (v) => (form.lang = v === 'ru' ? 'ru' : 'en')}
			/>
		</Field>
		<Field label={t('reports.form.channels')} error={errors.channel_ids}>
			<CheckList
				items={options.channels}
				label={t('reports.form.channels')}
				empty={t('reports.form.no_channels')}
				bind:picked={form.channel_ids}
			/>
		</Field>
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" onclick={close}>{t('common.cancel')}</Button>
		<Button type="submit" form="rs-form" disabled={busy}>
			{edited ? t('common.save') : t('reports.schedule.add')}
		</Button>
	{/snippet}
</Sheet>
