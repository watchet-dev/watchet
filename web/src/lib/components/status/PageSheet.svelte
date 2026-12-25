<script lang="ts">
	// Make or edit a status page. Field errors of the hub come back inline, any other error as an alert.
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/http.js';
	import type { PageLang, StatusObject, StatusPage } from '#lib/api/types/status.js';
	import Callout from '#lib/components/common/Callout.svelte';
	import Field from '#lib/components/common/Field.svelte';
	import { requestIds } from '#lib/components/common/requestIds.js';
	import SelectInput from '#lib/components/common/SelectInput.svelte';
	import Sheet from '#lib/components/common/Sheet.svelte';
	import SwitchField from '#lib/components/common/SwitchField.svelte';
	import { changed } from '#lib/components/common/unsaved.js';
	import ZoneInput from '#lib/components/common/ZoneInput.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { errorMessage, fieldErrors, fieldMessage } from '#lib/utils/errors.js';
	import { userTz } from '#lib/utils/time.js';
	import { statusActions } from './api.js';
	import BlocksField from './BlocksField.svelte';
	import { emptyPage, formFromPage, toDraft, validate, type PageForm } from './form.js';

	type Props = {
		open: boolean;
		slug: string;
		page?: StatusPage | null;
		objects: StatusObject[];
		onsaved: (edited: boolean) => void;
	};
	let { open = $bindable(), slug, page: edited = null, objects, onsaved }: Props = $props();

	const act = $derived(statusActions(slug));
	const blank = () =>
		emptyPage(userTz() || Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC');
	let form = $state<PageForm>(blank());
	let initial = $state.raw<PageForm>(blank());
	let errors = $state<Record<string, string>>({});
	let failure = $state<ApiError | null>(null);
	let busy = $state(false);
	let ridOf = requestIds();
	// A new name brings a new code, which only the hub knows.
	const code = $derived(edited && form.slug.trim() === edited.slug ? edited.code : '…');

	// Fills the form when the sheet opens; the polled list must not reset it while it is open.
	$effect(() => {
		if (!open) return;
		untrack(() => {
			errors = {};
			failure = null;
			ridOf = requestIds();
			form = edited ? formFromPage(edited) : blank();
			initial = $state.snapshot(form);
		});
	});

	function handleFailure(e: unknown) {
		if (!(e instanceof ApiError)) throw e;
		if (e.code === 'validation') errors = fieldErrors(e, 'status');
		else failure = e;
	}

	async function handleSubmit(ev: SubmitEvent) {
		ev.preventDefault();
		if (busy) return;
		errors = Object.fromEntries(
			Object.entries(validate(form)).map(([k, code]) => [k, fieldMessage(code, '', 'status')])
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
			handleFailure(e);
		} finally {
			busy = false;
		}
	}
</script>

<Sheet
	bind:open
	title={edited ? t('status.form.edit_title') : t('status.form.add_title')}
	dirty={changed(initial, form)}
	{busy}
>
	<form id="sp-form" class="flex flex-col gap-4" onsubmit={handleSubmit} novalidate>
		{#if failure}<Callout tone="danger">{errorMessage(failure, 'status')}</Callout>{/if}
		<SwitchField
			label={t('status.form.enabled')}
			hint={t('status.form.enabled_hint')}
			bind:checked={form.enabled}
		/>
		<Field label={t('status.form.title')} id="sp-title" error={errors.title}>
			<Input
				id="sp-title"
				maxlength={80}
				placeholder={t('status.form.title_example')}
				aria-invalid={!!errors.title}
				bind:value={form.title}
			/>
		</Field>
		<Field
			label={t('status.form.slug')}
			id="sp-slug"
			error={errors.slug}
			help={edited ? t('status.form.slug_edit_help') : t('status.form.slug_help')}
		>
			<div class="flex items-center gap-1.5">
				<span class="shrink-0 font-mono text-xs text-text-tertiary">/status/{code}/</span>
				<Input
					id="sp-slug"
					maxlength={64}
					autocomplete="off"
					autocapitalize="off"
					spellcheck="false"
					class="font-mono"
					aria-invalid={!!errors.slug}
					bind:value={form.slug}
				/>
			</div>
		</Field>
		<BlocksField bind:items={form.items} {objects} error={errors.items} />
		<Field label={t('status.form.intro')} id="sp-intro" optional error={errors.intro}>
			<Textarea
				id="sp-intro"
				rows={3}
				maxlength={500}
				aria-invalid={!!errors.intro}
				bind:value={form.intro}
			/>
		</Field>
		<div class="grid gap-4 sm:grid-cols-2">
			<Field
				label={t('status.form.lang')}
				id="sp-lang"
				help={form.lang === 'auto' ? t('status.form.lang_auto_help') : undefined}
				error={errors.lang}
			>
				<SelectInput
					id="sp-lang"
					bind:value={() => form.lang, (v: string) => (form.lang = v as PageLang)}
					options={[
						{ value: 'auto', label: t('status.form.lang_auto') },
						{ value: 'en', label: 'English' },
						{ value: 'ru', label: 'Русский' }
					]}
					invalid={!!errors.lang}
				/>
			</Field>
			<Field label={t('status.form.time_zone')} id="sp-tz" error={errors.time_zone}>
				<ZoneInput id="sp-tz" invalid={!!errors.time_zone} bind:value={form.time_zone} />
			</Field>
		</div>
		<SwitchField
			label={t('status.form.hide_incidents')}
			hint={t('status.form.hide_incidents_hint')}
			bind:checked={form.hide_incidents}
		/>
		<SwitchField
			label={t('status.form.indexed')}
			hint={t('status.form.indexed_hint')}
			bind:checked={form.indexed}
		/>
	</form>
	{#snippet footer(close)}
		<Button variant="ghost" onclick={close}>{t('common.cancel')}</Button>
		<Button type="submit" form="sp-form" disabled={busy}>
			{edited ? t('common.save') : t('status.add')}
		</Button>
	{/snippet}
</Sheet>
